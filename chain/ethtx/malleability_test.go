package ethtx

// Regression tests for #203: ParseSignedEIP1559 accepted two different
// raw encodings of the same transaction.
//
//   - a malleated signature (r, N-s) with the recovery bit flipped is
//     valid over the same payload and recovers the same sender, but
//     hashes differently
//   - a non-minimal RLP integer (0x0001 for 1) decodes to the same value
//     but hashes differently
//
// Either one lets a third party reissue a pending transaction under a
// hash its sender is not watching. Our eth transaction index (#179) and
// sent-transaction records are keyed by that hash.

import (
	mathbig "math/big"
	"testing"

	gocrypto "github.com/filecoin-project/go-crypto"
	"github.com/filecoin-project/go-state-types/big"
)

// signedFixture returns a freshly signed, canonical EIP-1559 transaction.
func signedFixture(t *testing.T) *Eth1559Tx {
	t.Helper()
	sk, err := gocrypto.GenerateKey()
	if err != nil {
		t.Fatalf("genkey: %v", err)
	}
	to := [20]byte{0xac, 0xc0, 0xa0, 0xcf, 0x13, 0x57, 0x1d, 0x30, 0xb4, 0xb8,
		0x63, 0x79, 0x96, 0xf5, 0xd6, 0xd7, 0x74, 0xd4, 0xfd, 0x62}
	tx := &Eth1559Tx{
		ChainID:              314159,
		Nonce:                7,
		To:                   &to,
		Value:                big.NewInt(0),
		MaxFeePerGas:         big.NewInt(1_500_000_000),
		MaxPriorityFeePerGas: big.NewInt(100_000),
		GasLimit:             5_000_000,
		Input:                []byte{0xde, 0xad, 0xbe, 0xef},
	}
	h, err := tx.SigningHash()
	if err != nil {
		t.Fatalf("SigningHash: %v", err)
	}
	sig, err := gocrypto.Sign(sk, h)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if err := tx.SetSignature(sig); err != nil {
		t.Fatalf("SetSignature: %v", err)
	}
	return tx
}

// The canonical form must still parse, and round-trip to the same hash.
func TestParseSignedEIP1559_CanonicalStillAccepted(t *testing.T) {
	tx := signedFixture(t)
	raw, err := tx.EncodeSigned()
	if err != nil {
		t.Fatalf("EncodeSigned: %v", err)
	}
	got, err := ParseSignedEIP1559(raw)
	if err != nil {
		t.Fatalf("canonical transaction must parse, got: %v", err)
	}
	want, err := tx.TxHash()
	if err != nil {
		t.Fatal(err)
	}
	gotHash, err := got.TxHash()
	if err != nil {
		t.Fatal(err)
	}
	if gotHash != want {
		t.Fatalf("round-trip hash mismatch")
	}
}

// The malleated twin recovers the same sender but hashes differently, so
// it must be rejected outright.
func TestParseSignedEIP1559_RejectsMalleatedSignature(t *testing.T) {
	tx := signedFixture(t)

	// Sanity: the signer produced a canonical low s.
	if tx.S.Int.Cmp(secp256k1HalfN) > 0 {
		t.Fatal("fixture should already have a low s")
	}
	originalSender, err := tx.Sender()
	if err != nil {
		t.Fatalf("Sender: %v", err)
	}

	// Build the twin: s' = N - s, v flipped.
	malleated := *tx
	flipped := new(mathbig.Int).Sub(secp256k1N, tx.S.Int)
	malleated.S = big.NewFromGo(flipped)
	if tx.V.Equals(big.NewInt(0)) {
		malleated.V = big.NewInt(1)
	} else {
		malleated.V = big.NewInt(0)
	}

	raw, err := malleated.EncodeSigned()
	if err != nil {
		t.Fatalf("EncodeSigned: %v", err)
	}

	parsed, perr := ParseSignedEIP1559(raw)
	if perr == nil {
		// Demonstrate the hazard explicitly when the guard is absent.
		sender, serr := parsed.Sender()
		if serr == nil && sender == originalSender {
			h1, _ := tx.TxHash()
			h2, _ := parsed.TxHash()
			t.Fatalf("malleated transaction accepted: same sender %x, different hashes %x vs %x", sender, h1, h2)
		}
		t.Fatal("malleated transaction must be rejected")
	}
	if got := perr.Error(); got == "" {
		t.Fatal("expected a descriptive error")
	}
}

func TestValidateSignatureValues(t *testing.T) {
	one := big.NewInt(1)
	halfN := big.NewFromGo(new(mathbig.Int).Set(secp256k1HalfN))
	halfNPlus1 := big.NewFromGo(new(mathbig.Int).Add(secp256k1HalfN, mathbig.NewInt(1)))
	nMinus1 := big.NewFromGo(new(mathbig.Int).Sub(secp256k1N, mathbig.NewInt(1)))
	n := big.NewFromGo(new(mathbig.Int).Set(secp256k1N))

	cases := []struct {
		name    string
		r, s    big.Int
		wantErr bool
	}{
		{"canonical", one, one, false},
		{"s exactly N/2 is allowed", one, halfN, false},
		{"r at N-1 is allowed", nMinus1, one, false},
		{"zero r", big.Zero(), one, true},
		{"zero s", one, big.Zero(), true},
		{"r equal to N", n, one, true},
		{"high s just over N/2", one, halfNPlus1, true},
		{"s equal to N", one, n, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validateSignatureValues(c.r, c.s)
			if c.wantErr && err == nil {
				t.Fatal("expected rejection")
			}
			if !c.wantErr && err != nil {
				t.Fatalf("expected acceptance, got %v", err)
			}
		})
	}
}

// Every integer field is minimally encoded, so a leading zero is a second
// encoding of the same transaction.
func TestParseSignedEIP1559_RejectsNonMinimalIntegers(t *testing.T) {
	tx := signedFixture(t)

	// Field index in the 12-element EIP-1559 list.
	fields := map[string]int{
		"chainId":              0,
		"nonce":                1,
		"maxPriorityFeePerGas": 2,
		"maxFeePerGas":         3,
		"gasLimit":             4,
		"value":                6,
		"r":                    10,
		"s":                    11,
	}
	for name, idx := range fields {
		t.Run(name, func(t *testing.T) {
			raw, err := tx.EncodeSigned()
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := DecodeRLP(raw[1:])
			if err != nil {
				t.Fatal(err)
			}
			list, ok := decoded.([]interface{})
			if !ok {
				t.Fatal("not a list")
			}
			cur, ok := list[idx].([]byte)
			if !ok {
				t.Fatalf("field %s is not a byte string", name)
			}
			// Prepend a zero byte: same value, different encoding.
			list[idx] = append([]byte{0x00}, cur...)

			reencoded, err := EncodeRLP(list)
			if err != nil {
				t.Fatalf("EncodeRLP: %v", err)
			}
			payload := append([]byte{EIP1559TxType}, reencoded...)

			if _, err := ParseSignedEIP1559(payload); err == nil {
				t.Fatalf("non-minimal %s accepted; one transaction now has two encodings", name)
			}
		})
	}
}

// A zero-valued field encodes as the empty string, which stays legal.
func TestParseSignedEIP1559_EmptyIntegerStillAccepted(t *testing.T) {
	tx := signedFixture(t)
	tx.Value = big.Zero()
	tx.Nonce = 0
	raw, err := tx.EncodeSigned()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseSignedEIP1559(raw); err != nil {
		t.Fatalf("zero fields encode as empty strings and must parse: %v", err)
	}
}
