package handlers

// Regression tests for #182: eth_getLogs reported a log's
// transactionHash as the Filecoin message CID digest. For a transaction
// that arrived over eth_sendRawTransaction the real hash is the keccak of
// the signed EIP-1559 envelope, so clients that took the log's
// transactionHash and fed it back into eth_getTransactionByHash /
// eth_getTransactionReceipt got "not found".

import (
	"context"
	"testing"

	gocrypto "github.com/filecoin-project/go-crypto"
	"github.com/filecoin-project/go-state-types/big"
	"github.com/ipfs/go-cid"

	"github.com/Reiers/lantern/chain/ethtx"
)

// buildDelegatedMessage returns a signed delegated (EIP-1559) Filecoin
// message, its CID, and the eth tx hash a client would know it by.
func buildDelegatedMessage(t *testing.T, chainID uint64) (cid.Cid, []byte, string) {
	t.Helper()
	sk, err := gocrypto.GenerateKey()
	if err != nil {
		t.Fatalf("genkey: %v", err)
	}
	to := [20]byte{0xac, 0xc0, 0xa0, 0xcf, 0x13, 0x57, 0x1d, 0x30, 0xb4, 0xb8,
		0x63, 0x79, 0x96, 0xf5, 0xd6, 0xd7, 0x74, 0xd4, 0xfd, 0x62}
	tx := &ethtx.Eth1559Tx{
		ChainID:              chainID,
		Nonce:                7,
		To:                   &to,
		Value:                big.NewInt(0),
		MaxFeePerGas:         big.NewInt(1_500_000_000),
		MaxPriorityFeePerGas: big.NewInt(100_000),
		GasLimit:             5_000_000,
		Input:                []byte{0xde, 0xad, 0xbe, 0xef},
	}
	signingHash, err := tx.SigningHash()
	if err != nil {
		t.Fatalf("SigningHash: %v", err)
	}
	sig, err := gocrypto.Sign(sk, signingHash)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if err := tx.SetSignature(sig); err != nil {
		t.Fatalf("SetSignature: %v", err)
	}
	sm, err := tx.ToSignedFilecoinMessage()
	if err != nil {
		t.Fatalf("ToSignedFilecoinMessage: %v", err)
	}
	raw, err := sm.Serialize()
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	h, err := tx.TxHash()
	if err != nil {
		t.Fatalf("TxHash: %v", err)
	}
	return sm.Cid(), raw, "0x" + hexLower(h[:])
}

func hexLower(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&0x0f])
	}
	return string(out)
}

// A delegated message must hash as its eth envelope, not as its CID.
func TestEthTxHashForMessage_DelegatedUsesEthHash(t *testing.T) {
	c := &ChainAPI{NetworkName: "calibration"}
	chainID := c.ethChainID()

	mc, raw, wantHash := buildDelegatedMessage(t, chainID)
	g := mapGetter{mc.String(): raw}

	got := c.ethTxHashForMessage(context.Background(), g, mc)
	if got != wantHash {
		t.Fatalf("delegated tx hash mismatch:\n got  %s\n want %s", got, wantHash)
	}
	if cidHash := EthHashFromCid(mc); got == cidHash {
		t.Fatalf("hash still equals the message CID digest (%s): #182 not fixed", cidHash)
	}
}

// An unfetchable body must fall back to the CID digest (pre-#182
// behaviour), never an empty or bogus hash.
func TestEthTxHashForMessage_FallsBackToCid(t *testing.T) {
	c := &ChainAPI{NetworkName: "calibration"}
	mc, _, _ := buildDelegatedMessage(t, c.ethChainID())
	g := mapGetter{}

	got := c.ethTxHashForMessage(context.Background(), g, mc)
	if want := EthHashFromCid(mc); got != want {
		t.Fatalf("fallback mismatch:\n got  %s\n want %s", got, want)
	}
}

// The resolver must not be called when no log matches the filter: a
// 7-day scan would otherwise fetch every message body in range.
func TestLogsForReceipt_HashResolvedLazily(t *testing.T) {
	c := &ChainAPI{NetworkName: "calibration"}
	mc, raw, _ := buildDelegatedMessage(t, c.ethChainID())
	g := mapGetter{mc.String(): raw}

	resolved := 0
	thunk := func() string {
		resolved++
		return c.ethTxHashForMessage(context.Background(), g, mc)
	}

	// An undefined events root yields no logs, so the thunk must stay
	// untouched.
	logIndex := uint64(0)
	f := ethLogFilter{}
	_, _ = c.logsForReceipt(context.Background(), g, cid.Undef, &f, thunk, "0x0", "0xblock", "0x1", &logIndex)
	if resolved != 0 {
		t.Fatalf("tx hash resolved %d times with no matching logs; must be lazy", resolved)
	}
}
