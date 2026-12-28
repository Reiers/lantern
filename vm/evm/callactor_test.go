package evm

// Tests for the plain-value-send subset of the FEVM call_actor /
// call_actor_id precompiles (lantern#199).
//
// The shape that matters: PDPVerifier.provePossession burns its proof fee
// and FilecoinPay.settleRail pays its payees through these precompiles,
// both *before* the code that actually reverts. Faulting at the burn made
// eth_estimateGas fall back to its heuristic, so Curio broadcast
// transactions that reverted on chain.

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/holiman/uint256"
)

var (
	callActorAddr   = Address{0: 0xfe, 19: 0x03}
	callActorIDAddr = Address{0: 0xfe, 19: 0x05}
)

// callActorInput builds the solidity-ABI input for call_actor_id.
func callActorIDInput(method uint64, value uint64, flags uint64, codec uint64, actorID uint64, params []byte) []byte {
	in := make([]byte, 7*32+len(params))
	putWord(in[0:], method)
	putWord(in[32:], value)
	putWord(in[64:], flags)
	putWord(in[96:], codec)
	putWord(in[128:], 192) // params offset
	putWord(in[160:], actorID)
	putWord(in[192:], uint64(len(params)))
	copy(in[224:], params)
	return in
}

// callActorInputAddr builds the solidity-ABI input for call_actor, whose
// last header word points at a length-prefixed Filecoin address.
func callActorInputAddr(method, value, flags, codec uint64, fAddr []byte, params []byte) []byte {
	in := make([]byte, 9*32+len(params)+len(fAddr))
	putWord(in[0:], method)
	putWord(in[32:], value)
	putWord(in[64:], flags)
	putWord(in[96:], codec)
	putWord(in[128:], 192) // params offset
	putWord(in[160:], 256) // address offset
	putWord(in[192:], uint64(len(params)))
	copy(in[224:], params)
	putWord(in[256:], uint64(len(fAddr)))
	copy(in[288:], fAddr)
	return in
}

func putWord(dst []byte, v uint64) {
	var w uint256.Int
	w.SetUint64(v)
	b := w.Bytes32()
	copy(dst, b[:])
}

// newCallActorIP builds an interpreter whose self is a funded contract.
func newCallActorIP(t *testing.T, selfBal uint64, kinds map[Address]ActorKind) (*interpreter, *testBackend, Address) {
	t.Helper()
	self := addr(2)
	tb := newTestBackend()
	tb.balances[self] = *uint256.NewInt(selfBal)
	be := &kindBackend{testBackend: tb, kinds: kinds}
	cs := &callState{b: be, ov: newOverlay(), origin: addr(1)}
	ip := &interpreter{b: be, cs: cs, ov: cs.ov, self: self, caller: addr(1)}
	return ip, tb, self
}

// A burn through call_actor_id moves value and returns FEVM's success
// encoding.
func TestCallActorID_PlainSendMovesValue(t *testing.T) {
	burn := maskedIDAddress(99) // f099 burnt funds
	ip, _, self := newCallActorIP(t, 5000, map[Address]ActorKind{burn: ActorAccount})

	in := callActorIDInput(0, 1200, 0, 0, 99, nil)
	out, ok, err := ip.callPrecompile(callActorIDAddr, in, DELEGATECALL)
	if err != nil || !ok {
		t.Fatalf("call_actor_id: ok=%v err=%v", ok, err)
	}

	// exit_code 0 | codec 0 | offset 0x60 | length 0
	want := make([]byte, 128)
	want[2*32+31] = 0x60
	if !bytes.Equal(out, want) {
		t.Fatalf("output encoding:\n got  %s\n want %s", hex.EncodeToString(out), hex.EncodeToString(want))
	}

	selfBal, err := ip.cs.balanceOf(self)
	if err != nil {
		t.Fatal(err)
	}
	if selfBal.Uint64() != 3800 {
		t.Fatalf("sender balance = %d, want 3800", selfBal.Uint64())
	}
	burnBal, err := ip.cs.balanceOf(burn)
	if err != nil {
		t.Fatal(err)
	}
	if burnBal.Uint64() != 1200 {
		t.Fatalf("burn balance = %d, want 1200", burnBal.Uint64())
	}
}

// call_actor resolves a raw Filecoin ID address and an f410 delegated
// address; both are reachable without a state lookup.
func TestCallActor_ResolvesAddressForms(t *testing.T) {
	t.Run("id address", func(t *testing.T) {
		target := maskedIDAddress(99)
		ip, _, _ := newCallActorIP(t, 5000, map[Address]ActorKind{target: ActorAccount})
		// protocol 0 || uvarint(99)
		in := callActorInputAddr(0, 500, 0, 0, []byte{0x00, 99}, nil)
		if _, ok, err := ip.callPrecompile(callActorAddr, in, DELEGATECALL); err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		if b, _ := ip.cs.balanceOf(target); b.Uint64() != 500 {
			t.Fatalf("target balance = %d, want 500", b.Uint64())
		}
	})

	t.Run("f410 delegated address", func(t *testing.T) {
		var target Address
		for i := range target {
			target[i] = byte(i + 1)
		}
		ip, _, _ := newCallActorIP(t, 5000, map[Address]ActorKind{target: ActorAccount})
		// protocol 4 || uvarint(10) || 20-byte subaddress
		fAddr := append([]byte{0x04, 10}, target[:]...)
		in := callActorInputAddr(0, 700, 0, 0, fAddr, nil)
		if _, ok, err := ip.callPrecompile(callActorAddr, in, DELEGATECALL); err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		if b, _ := ip.cs.balanceOf(target); b.Uint64() != 700 {
			t.Fatalf("target balance = %d, want 700", b.Uint64())
		}
	})
}

// Everything outside the modeled subset must still fault with
// ErrUnsupported so the caller falls back, never a fabricated success.
func TestCallActor_UnmodeledShapesFault(t *testing.T) {
	burn := maskedIDAddress(99)
	kinds := map[Address]ActorKind{
		burn:                  ActorAccount,
		maskedIDAddress(1234): ActorNative,
	}

	cases := []struct {
		name string
		op   OpCode
		in   []byte
		addr Address
	}{
		{"plain CALL is forbidden", CALL, callActorIDInput(0, 10, 0, 0, 99, nil), callActorIDAddr},
		{"staticcall is forbidden", STATICCALL, callActorIDInput(0, 10, 0, 0, 99, nil), callActorIDAddr},
		{"real method not executed", DELEGATECALL, callActorIDInput(3844450837, 10, 0, 0, 99, nil), callActorIDAddr},
		{"read-only flag", DELEGATECALL, callActorIDInput(0, 10, 1, 0, 99, nil), callActorIDAddr},
		{"cbor params payload", DELEGATECALL, callActorIDInput(0, 10, 0, 0x51, 99, []byte{0xa0}), callActorIDAddr},
		{"params with codec 0", DELEGATECALL, callActorIDInput(0, 10, 0, 0, 99, []byte{0xa0}), callActorIDAddr},
		{"native actor target", DELEGATECALL, callActorIDInput(0, 10, 0, 0, 1234, nil), callActorIDAddr},
		{"unknown id target", DELEGATECALL, callActorIDInput(0, 10, 0, 0, 7777, nil), callActorIDAddr},
		{"value exceeds balance", DELEGATECALL, callActorIDInput(0, 999999, 0, 0, 99, nil), callActorIDAddr},
		{"secp address needs lookup", DELEGATECALL, callActorInputAddr(0, 10, 0, 0, append([]byte{0x01}, bytes.Repeat([]byte{0xab}, 20)...), nil), callActorAddr},
		{"wrong f4 namespace", DELEGATECALL, callActorInputAddr(0, 10, 0, 0, append([]byte{0x04, 11}, bytes.Repeat([]byte{0xab}, 20)...), nil), callActorAddr},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ip, _, self := newCallActorIP(t, 5000, kinds)
			_, _, err := ip.callPrecompile(c.addr, c.in, c.op)
			if !errors.Is(err, ErrUnsupported) {
				t.Fatalf("want ErrUnsupported, got %v", err)
			}
			// A faulted precompile must not have moved anything.
			if b, _ := ip.cs.balanceOf(self); b.Uint64() != 5000 {
				t.Fatalf("balance changed on a faulted call: %d", b.Uint64())
			}
		})
	}
}

// A zero-value send needs no balance and no target classification.
func TestCallActorID_ZeroValueSucceeds(t *testing.T) {
	ip, _, _ := newCallActorIP(t, 0, map[Address]ActorKind{})
	in := callActorIDInput(0, 0, 0, 0, 1234, nil)
	if _, ok, err := ip.callPrecompile(callActorIDAddr, in, DELEGATECALL); err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

// A read-only (STATICCALL) context must refuse a value-moving send.
func TestCallActorID_ReadOnlyContextRefusesValue(t *testing.T) {
	burn := maskedIDAddress(99)
	ip, _, _ := newCallActorIP(t, 5000, map[Address]ActorKind{burn: ActorAccount})
	ip.readonly = true
	in := callActorIDInput(0, 10, 0, 0, 99, nil)
	if _, _, err := ip.callPrecompile(callActorIDAddr, in, DELEGATECALL); err == nil {
		t.Fatal("want an error in a read-only context")
	}
}

// End-to-end through the interpreter: a contract that burns a fee via
// call_actor_id and then reverts must now reach its revert instead of
// faulting at the burn. This is the exact provePossession shape.
func TestCallActorID_EndToEndBurnThenRevert(t *testing.T) {
	burn := maskedIDAddress(99)
	sender, c := addr(1), addr(2)
	tb := newTestBackend()
	be := &kindBackend{testBackend: tb, kinds: map[Address]ActorKind{
		sender: ActorAccount, burn: ActorAccount,
	}}
	tb.balances[sender] = *uint256.NewInt(100000)
	tb.balances[c] = *uint256.NewInt(50000)

	// Build the call_actor_id ABI input in memory, DELEGATECALL the
	// precompile, then revert with the message the real contract would.
	fee := 1200
	body := []any{
		fee, 32, MSTORE, // word 1: value
		192, 128, MSTORE, // word 4: params offset
		99, 160, MSTORE, // word 5: actor id (f099)
		// DELEGATECALL(gas, 0xfe..05, in=0, insize=224, ret=0, retsize=0)
		PUSH0, PUSH0, 224, PUSH0, callActorIDAddr, GAS, DELEGATECALL, POP,
	}
	body = append(body, revertWith("ProvingPeriodPassed")...)
	tb.code[c] = asm(body...)
	res, err := CallWithValue(be, sender, c, nil, *uint256.NewInt(2000))
	if err != nil {
		t.Fatalf("burn should be modeled, got fault: %v", err)
	}
	if !res.Reverted || !bytes.Contains(res.Return, []byte("ProvingPeriodPassed")) {
		t.Fatalf("want the contract's own revert, got %+v", res)
	}
}

func TestEthAddrFromFilecoinBytes(t *testing.T) {
	// ID address with a multi-byte varint (id 300).
	if got, ok := ethAddrFromFilecoinBytes([]byte{0x00, 0xac, 0x02}); !ok || got != maskedIDAddress(300) {
		t.Fatalf("id 300: got %x ok=%v", got, ok)
	}
	// Trailing junk after the varint is rejected.
	if _, ok := ethAddrFromFilecoinBytes([]byte{0x00, 99, 0x01}); ok {
		t.Fatal("trailing bytes after an ID varint must be rejected")
	}
	// f410 with a short subaddress is rejected.
	if _, ok := ethAddrFromFilecoinBytes([]byte{0x04, 10, 0x01, 0x02}); ok {
		t.Fatal("short f410 subaddress must be rejected")
	}
	// BLS (protocol 3) needs a state lookup.
	if _, ok := ethAddrFromFilecoinBytes(append([]byte{0x03}, bytes.Repeat([]byte{0x01}, 48)...)); ok {
		t.Fatal("bls address must be rejected")
	}
	// Empty / truncated input.
	if _, ok := ethAddrFromFilecoinBytes([]byte{0x00}); ok {
		t.Fatal("truncated address must be rejected")
	}
}
