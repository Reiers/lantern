package handlers

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/filecoin-project/go-address"
	hamtipld "github.com/filecoin-project/go-hamt-ipld/v3"
	"github.com/filecoin-project/go-state-types/big"
	account19 "github.com/filecoin-project/go-state-types/builtin/v19/account"
	init19 "github.com/filecoin-project/go-state-types/builtin/v19/init"
	"github.com/ipfs/go-cid"
	cbg "github.com/whyrusleeping/cbor-gen"

	"github.com/Reiers/lantern/chain/trustedroot"
	"github.com/Reiers/lantern/chain/types"
	"github.com/Reiers/lantern/state/accessor"
	"github.com/Reiers/lantern/state/hamt"
	"github.com/Reiers/lantern/wallet"
)

// stubPublisher records published messages and satisfies MpoolPublisher.
type stubPublisher struct {
	mu        sync.Mutex
	published []*types.SignedMessage
}

func (s *stubPublisher) Publish(_ context.Context, sm *types.SignedMessage) (cid.Cid, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.published = append(s.published, sm)
	return sm.Cid(), nil
}

func newWalletCAPI(t *testing.T) (*ChainAPI, *wallet.Wallet, *stubPublisher) {
	t.Helper()
	w, err := wallet.New(context.Background(), t.TempDir(), "")
	if err != nil {
		t.Fatalf("wallet.New: %v", err)
	}
	c := newCAPI()
	c.Wallet = w
	pub := &stubPublisher{}
	c.Mpool = pub
	return c, w, pub
}

// lantern#146: MpoolPushMessage must not mutate the caller's message.
// The old implementation did `*msg = *estim`, writing the estimated gas
// values (and filled nonce) back through the caller's pointer.
func TestMpoolPushMessage_DoesNotMutateCaller(t *testing.T) {
	c, w, pub := newWalletCAPI(t)
	from, err := w.NewAddress(context.Background(), wallet.KTSecp256k1)
	if err != nil {
		t.Fatalf("new address: %v", err)
	}

	msgIn := &types.Message{
		From:  from,
		To:    from,
		Value: big.Zero(),
		Nonce: 7, // preset: skips the nonce lookup (no accessor in this test)
		// GasLimit deliberately 0: the estimator fills it on the copy.
		GasLimit:   0,
		GasFeeCap:  big.NewInt(200),
		GasPremium: big.NewInt(100),
		Method:     0,
	}

	sm, err := c.MpoolPushMessage(context.Background(), msgIn, nil)
	if err != nil {
		t.Fatalf("MpoolPushMessage: %v", err)
	}
	if msgIn.GasLimit != 0 {
		t.Fatalf("caller's message was mutated: GasLimit=%d, want 0", msgIn.GasLimit)
	}
	if sm.Message.GasLimit == 0 {
		t.Fatal("signed message should carry the estimated GasLimit")
	}
	if sm.Message.Nonce != 7 {
		t.Fatalf("signed nonce = %d, want 7", sm.Message.Nonce)
	}
	if len(pub.published) != 1 {
		t.Fatalf("expected 1 published message, got %d", len(pub.published))
	}
}

// lantern#146: GasPremium > GasFeeCap after estimation must be rejected
// (such a message is invalid; lotus errors the same way).
func TestMpoolPushMessage_PremiumAboveFeeCapRejected(t *testing.T) {
	c, w, pub := newWalletCAPI(t)
	from, err := w.NewAddress(context.Background(), wallet.KTSecp256k1)
	if err != nil {
		t.Fatalf("new address: %v", err)
	}

	msgIn := &types.Message{
		From:       from,
		To:         from,
		Value:      big.Zero(),
		Nonce:      1,
		GasLimit:   1_000_000,
		GasFeeCap:  big.NewInt(100),
		GasPremium: big.NewInt(200), // > fee cap
		Method:     0,
	}

	if _, err := c.MpoolPushMessage(context.Background(), msgIn, nil); err == nil {
		t.Fatal("expected error for GasPremium > GasFeeCap")
	}
	if len(pub.published) != 0 {
		t.Fatalf("nothing must be published on rejection, got %d", len(pub.published))
	}
}

// lantern#146: concurrent pushes from the same sender must serialize on
// the per-sender lock (run with -race; the old code had no lock at all).
func TestMpoolPushMessage_ConcurrentSameSender(t *testing.T) {
	c, w, pub := newWalletCAPI(t)
	from, err := w.NewAddress(context.Background(), wallet.KTSecp256k1)
	if err != nil {
		t.Fatalf("new address: %v", err)
	}

	const n = 8
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(nonce uint64) {
			defer wg.Done()
			msg := &types.Message{
				From:       from,
				To:         from,
				Value:      big.Zero(),
				Nonce:      nonce + 1, // preset nonces (no accessor)
				GasLimit:   1_000_000,
				GasFeeCap:  big.NewInt(200),
				GasPremium: big.NewInt(100),
				Method:     0,
			}
			if _, err := c.MpoolPushMessage(context.Background(), msg, nil); err != nil {
				t.Errorf("push nonce %d: %v", nonce+1, err)
			}
		}(uint64(i))
	}
	wg.Wait()
	if len(pub.published) != n {
		t.Fatalf("expected %d published, got %d", n, len(pub.published))
	}
}

// calibration actors v19 account code CID.
var testAccountCode = cid.MustParse("bafk2bzaceae7l4sbdybed5obaoen6couskj6feiisy7wgpjam2ztpwuj3cntu")

const (
	testSenderID    = 1001
	testSenderNonce = 5
)

func putHAMT(t *testing.T, bs *hamt.MemBlockStore, kv map[string][]byte) cid.Cid {
	t.Helper()
	ctx := context.Background()
	cst := hamt.CborStoreFromMem(bs)
	node, err := hamtipld.NewNode(cst, hamtipld.UseTreeBitWidth(hamt.FilBitWidth), hamtipld.UseHashFunction(hamtipld.HashFunc(hamt.FilHash)))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range kv {
		if err := node.Set(ctx, k, &cbg.Deferred{Raw: v}); err != nil {
			t.Fatal(err)
		}
	}
	if err := node.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	root, err := cst.Put(ctx, node)
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func marshalCBOR(t *testing.T, m cbg.CBORMarshaler) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := m.MarshalCBOR(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// headFailGetter fails the first `fails` reads of block c.
type headFailGetter struct {
	hamt.BlockGetter
	c     cid.Cid
	fails atomic.Int32
}

func (g *headFailGetter) Get(ctx context.Context, c cid.Cid) ([]byte, error) {
	if c == g.c && g.fails.Add(-1) >= 0 {
		return nil, errors.New("block unavailable")
	}
	return g.BlockGetter.Get(ctx, c)
}

// newFundedCAPI is newWalletCAPI plus a state tree in which the returned
// wallet address is account f01001 with the given balance. The getter can
// be told to fail reads of that account's state.
func newFundedCAPI(t *testing.T, balance big.Int) (*ChainAPI, address.Address, *stubPublisher, *headFailGetter) {
	t.Helper()
	c, w, pub := newWalletCAPI(t)
	from, err := w.NewAddress(context.Background(), wallet.KTSecp256k1)
	if err != nil {
		t.Fatalf("new address: %v", err)
	}

	bs := hamt.NewMemBlockStore()
	senderID := cbg.CborInt(testSenderID)
	addrMap := putHAMT(t, bs, map[string][]byte{string(from.Bytes()): marshalCBOR(t, &senderID)})
	initHead := putCBOR(t, bs, marshalCBOR(t, &init19.State{AddressMap: addrMap, NextID: testSenderID + 1, NetworkName: "test"}))
	acctHead := putCBOR(t, bs, marshalCBOR(t, &account19.State{Address: from}))

	actor := func(head cid.Cid, nonce uint64, bal big.Int) []byte {
		return marshalCBOR(t, &types.ActorV5{Code: testAccountCode, Head: head, Nonce: nonce, Balance: bal})
	}
	initAddr, _ := address.NewIDAddress(1)
	idAddr, _ := address.NewIDAddress(testSenderID)
	actors := putHAMT(t, bs, map[string][]byte{
		string(initAddr.Bytes()): actor(initHead, 0, big.Zero()),
		string(idAddr.Bytes()):   actor(acctHead, testSenderNonce, balance),
	})

	var rb bytes.Buffer
	cw := cbg.NewCborWriter(&rb)
	_ = cw.WriteMajorTypeHeader(cbg.MajArray, 3)
	_ = cw.WriteMajorTypeHeader(cbg.MajUnsignedInt, 5)
	_ = cbg.WriteCid(cw, actors)
	_ = cbg.WriteCid(cw, putCBOR(t, bs, []byte{0x80}))

	bg := &headFailGetter{BlockGetter: bs, c: acctHead}
	c.Accessor = accessor.New(&trustedroot.TrustedRoot{StateRoot: putCBOR(t, bs, rb.Bytes())}, bg)
	return c, from, pub, bg
}

func testPushMsg(from address.Address) *types.Message {
	return &types.Message{
		From:       from,
		To:         from,
		Value:      big.Zero(),
		GasLimit:   1_000_000,
		GasFeeCap:  big.NewInt(200),
		GasPremium: big.NewInt(100),
	}
}

// lantern#146: an ID-typed From is signed as the pubkey address.
func TestMpoolPushMessage_RewritesIDFrom(t *testing.T) {
	c, from, pub, _ := newFundedCAPI(t, big.NewInt(1e18))
	idAddr, _ := address.NewIDAddress(testSenderID)
	msgIn := testPushMsg(idAddr)

	sm, err := c.MpoolPushMessage(context.Background(), msgIn, nil)
	if err != nil {
		t.Fatalf("MpoolPushMessage: %v", err)
	}
	if sm.Message.From != from {
		t.Fatalf("signed From = %s, want %s", sm.Message.From, from)
	}
	if msgIn.From != idAddr || msgIn.Nonce != 0 {
		t.Fatalf("caller's message was mutated: From=%s Nonce=%d", msgIn.From, msgIn.Nonce)
	}
	if len(pub.published) != 1 {
		t.Fatalf("expected 1 published message, got %d", len(pub.published))
	}
}

// lantern#146: when an ID-typed From can't be resolved the push must fail.
// Signing resolves the address again, so carrying on could sign and publish
// a message whose From is still the ID address.
func TestMpoolPushMessage_UnresolvedIDFromRejected(t *testing.T) {
	c, _, pub, bg := newFundedCAPI(t, big.NewInt(1e18))
	bg.fails.Store(1)
	idAddr, _ := address.NewIDAddress(testSenderID)

	if sm, err := c.MpoolPushMessage(context.Background(), testPushMsg(idAddr), nil); err == nil {
		t.Fatalf("expected error for unresolved From, signed From = %s", sm.Message.From)
	}
	if len(pub.published) != 0 {
		t.Fatalf("nothing must be published on rejection, got %d", len(pub.published))
	}
}

// pendingPublisher also lists what it published, so nonces stack like they
// do on net/mpool.Pool.
type pendingPublisher struct{ stubPublisher }

func (p *pendingPublisher) Pending() []*types.SignedMessage {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]*types.SignedMessage(nil), p.published...)
}

// lantern#146: concurrent pushes that leave the nonce to the node must each
// get their own, whether From is the pubkey or the ID address.
func TestMpoolPushMessage_ConcurrentNonces(t *testing.T) {
	c, from, _, _ := newFundedCAPI(t, big.NewInt(1e18))
	pub := &pendingPublisher{}
	c.Mpool = pub
	idAddr, _ := address.NewIDAddress(testSenderID)

	const n = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		msg := testPushMsg(from)
		if i%2 == 1 {
			msg.From = idAddr
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := c.MpoolPushMessage(context.Background(), msg, nil); err != nil {
				t.Errorf("push: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()

	if len(pub.published) != n {
		t.Fatalf("expected %d published, got %d", n, len(pub.published))
	}
	for i, sm := range pub.published {
		if want := uint64(testSenderNonce + i); sm.Message.Nonce != want {
			t.Errorf("message %d: nonce = %d, want %d", i, sm.Message.Nonce, want)
		}
	}
}

// lantern#146: balance must cover Value + GasFeeCap*GasLimit.
func TestMpoolPushMessage_BalanceCheck(t *testing.T) {
	const value = 1000
	required := big.NewInt(value + 200*1_000_000)

	for _, tc := range []struct {
		name    string
		balance big.Int
		wantErr bool
	}{
		{"exact", required, false},
		{"one short", big.Sub(required, big.NewInt(1)), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, from, pub, _ := newFundedCAPI(t, tc.balance)
			msg := testPushMsg(from)
			msg.Value = big.NewInt(value)

			_, err := c.MpoolPushMessage(context.Background(), msg, nil)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "not enough funds") {
					t.Fatalf("err = %v, want not enough funds", err)
				}
				if len(pub.published) != 0 {
					t.Fatalf("nothing must be published on rejection, got %d", len(pub.published))
				}
				return
			}
			if err != nil {
				t.Fatalf("MpoolPushMessage: %v", err)
			}
		})
	}
}
