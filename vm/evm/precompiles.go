package evm

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"

	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	decdsa "github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/holiman/uint256"
	"golang.org/x/crypto/ripemd160" //nolint:staticcheck // EVM precompile 0x03 is defined as RIPEMD-160.
)

// Precompile addressing follows builtin-actors
// actors/evm/src/interpreter/precompiles/mod.rs: 0x00..00NN are the
// Ethereum precompiles, 0xfe00..00NN the FEVM native precompiles, plus the
// P256VERIFY special case at 0x00..0100.

const nativePrecompilePrefix = 0xfe

var p256VerifyAddress = Address{18: 0x01}

// isReservedPrecompileAddress mirrors is_reserved_precompile_address: CALLs
// to these addresses never reach an actor.
func isReservedPrecompileAddress(a Address) bool {
	if a == p256VerifyAddress {
		return true
	}
	if a[0] != 0x00 && a[0] != nativePrecompilePrefix {
		return false
	}
	for _, b := range a[1:19] {
		if b != 0 {
			return false
		}
	}
	return a[19] > 0
}

// isFEVMPrecompile mirrors Precompiles::is_precompile (a defined
// precompile, per the actors v19 tables). EXTCODE* report these as
// existing-but-empty.
func isFEVMPrecompile(a Address) bool {
	if !isReservedPrecompileAddress(a) {
		return false
	}
	if a == p256VerifyAddress {
		return true
	}
	idx := a[19]
	if a[0] == nativePrecompilePrefix {
		// resolve_address, lookup_delegated_address, call_actor,
		// (0x04 get_actor_type disabled), call_actor_id, get_randomness
		return idx >= 1 && idx <= 6 && idx != 4
	}
	// 0x01..0x09 Ethereum, 0x0a unused, 0x0b..0x11 BLS12-381
	return idx >= 1 && idx <= 0x11 && idx != 0x0a
}

// callPrecompile runs the precompile at addr. Implemented: ecrecover
// (0x01), sha256 (0x02), ripemd160 (0x03), identity (0x04), each with the
// FEVM's exact output rules (precompiles/evm.rs), plus the plain-value-send
// subset of the native call_actor (0xfe..03) and call_actor_id (0xfe..05)
// precompiles (see callActorSend, lantern#199). Every other reserved
// address faults with ErrUnsupported so the call falls back instead of
// returning the empty success a missing actor would produce.
//
// op is the instruction that reached the precompile; call_actor is only
// callable by DELEGATECALL (precompiles/fvm.rs call_actor_shared).
func (ip *interpreter) callPrecompile(addr Address, input []byte, op OpCode) ([]byte, bool, error) {
	if addr[0] == 0x00 && addr != p256VerifyAddress {
		switch addr[19] {
		case 0x01:
			return ecrecover(input), true, nil
		case 0x02:
			h := sha256.Sum256(input)
			return h[:], true, nil
		case 0x03:
			hh := ripemd160.New()
			hh.Write(input)
			out := make([]byte, 12, 32)
			return hh.Sum(out), true, nil
		case 0x04:
			return append([]byte(nil), input...), true, nil
		}
	}
	if addr[0] == nativePrecompilePrefix {
		switch addr[19] {
		case 0x03:
			return ip.callActorSend(input, op, false)
		case 0x05:
			return ip.callActorSend(input, op, true)
		}
	}
	return nil, false, fmt.Errorf("%w: precompile %x is not implemented locally", ErrUnsupported, addr)
}

// evmWordSize is the FEVM's EVM_WORD_SIZE.
const evmWordSize = 32

// callActorSend models the one shape of call_actor / call_actor_id that
// matters for estimating a PDP transaction: a plain value send
// (METHOD_SEND, no params) to an account-type or EVM actor.
//
// Why this exists (lantern#199): PDPVerifier.provePossession burns the
// proof fee, and FilecoinPay.settleRail pays its payees, through these
// precompiles. Both do it *before* the code that actually reverts (FWSS
// ProvingPeriodPassed, settleRail exit 7). With the precompile
// unimplemented, execution faulted at the burn and eth_estimateGas fell
// back to its heuristic, so Curio broadcast transactions that reverted on
// chain and burned gas.
//
// Modelling only the plain send keeps this honest: every other shape
// (non-zero method, read-only flag, a params payload, an address we cannot
// resolve locally, a native-actor target, a balance that cannot cover the
// value) still faults with ErrUnsupported and falls back exactly as before.
// Nothing is ever transferred on chain; the move lands on the ephemeral
// overlay like every other CALL{value} (#195).
//
// Input (solidity ABI, no selector, precompiles/fvm.rs):
//
//	u64   method
//	u256  value
//	u64   flags          (1 read-only, 0 otherwise)
//	u64   codec          (0 for "nothing")
//	u32   params offset
//	u64   address offset, or the actor id itself for call_actor_id
//
// Output on success:
//
//	i256  exit_code (0)
//	u64   codec (0)
//	u256  offset (0x60)
//	u256  return length (0)
func (ip *interpreter) callActorSend(input []byte, op OpCode, byID bool) ([]byte, bool, error) {
	if op != DELEGATECALL {
		return nil, false, fmt.Errorf("%w: call_actor via %s at pc %d (FEVM allows DELEGATECALL only)", ErrUnsupported, op, ip.pc)
	}
	r := abiReader(input)
	methodW, value, flagsW := r.word(0), r.word(1), r.word(2)
	codecW, paramsOffW, idOrOffW := r.word(3), r.word(4), r.word(5)
	method, ok1 := methodW.Uint64WithOverflow()
	flags, ok3 := flagsW.Uint64WithOverflow()
	codec, ok4 := codecW.Uint64WithOverflow()
	paramsOff, ok5 := paramsOffW.Uint64WithOverflow()
	idOrOff, ok6 := idOrOffW.Uint64WithOverflow()
	if ok1 || ok3 || ok4 || ok5 || ok6 {
		return nil, false, fmt.Errorf("%w: call_actor parameter overflows at pc %d", ErrUnsupported, ip.pc)
	}

	// METHOD_SEND only. A real method call would run actor code we do not
	// execute locally.
	if method != 0 {
		return nil, false, fmt.Errorf("%w: call_actor method %d at pc %d is not executed locally (only METHOD_SEND)", ErrUnsupported, method, ip.pc)
	}
	if flags != 0 {
		return nil, false, fmt.Errorf("%w: call_actor flags %d at pc %d are not modeled locally", ErrUnsupported, flags, ip.pc)
	}
	// codec 0 with empty params is the "no params" case; anything else
	// carries a CBOR payload for an actor method we do not run.
	paramsLen, pok := r.lenAt(paramsOff)
	if !pok {
		return nil, false, fmt.Errorf("%w: call_actor params are truncated at pc %d", ErrUnsupported, ip.pc)
	}
	if codec != 0 || paramsLen != 0 {
		return nil, false, fmt.Errorf("%w: call_actor with a %d-byte params payload (codec %#x) at pc %d is not executed locally", ErrUnsupported, paramsLen, codec, ip.pc)
	}

	var to Address
	if byID {
		to = maskedIDAddress(idOrOff)
	} else {
		len2, aok := r.lenAt(idOrOff)
		if !aok {
			return nil, false, fmt.Errorf("%w: call_actor address is truncated at pc %d", ErrUnsupported, ip.pc)
		}
		raw, rok := r.bytesAt(idOrOff+evmWordSize, len2)
		if !rok {
			return nil, false, fmt.Errorf("%w: call_actor address is truncated at pc %d", ErrUnsupported, ip.pc)
		}
		var aok2 bool
		to, aok2 = ethAddrFromFilecoinBytes(raw)
		if !aok2 {
			return nil, false, fmt.Errorf("%w: call_actor target address %x at pc %d cannot be resolved locally", ErrUnsupported, raw, ip.pc)
		}
	}

	if !value.IsZero() && ip.readonly {
		return nil, false, ip.errReadOnly(op)
	}
	if !value.IsZero() {
		kind, _, err := ip.actorKind(to)
		if err != nil {
			return nil, false, err
		}
		switch {
		case kind == ActorNative:
			return nil, false, fmt.Errorf("%w: call_actor value to native actor %x at pc %d is not modeled locally", ErrUnsupported, to, ip.pc)
		case kind == ActorNotFound && isMaskedIDAddress(to):
			return nil, false, fmt.Errorf("%w: call_actor value to unknown ID address %x at pc %d is not modeled locally", ErrUnsupported, to, ip.pc)
		}
		// send_raw debits the actor whose context we are in. DELEGATECALL
		// preserves self, so that is ip.self.
		bal, err := ip.cs.balanceOf(ip.self)
		if err != nil {
			return nil, false, err
		}
		if bal.Lt(&value) {
			return nil, false, fmt.Errorf("%w: call_actor value %s exceeds balance %s at pc %d (failed send not modeled locally)", ErrUnsupported, value.Dec(), bal.Dec(), ip.pc)
		}
		if err := ip.cs.transfer(ip.self, to, value); err != nil {
			return nil, false, fmt.Errorf("%w: call_actor send at pc %d: %v", ErrUnsupported, ip.pc, err)
		}
	}

	// exit_code 0 | codec 0 | offset 0x60 | return length 0.
	out := make([]byte, 4*evmWordSize)
	out[2*evmWordSize+31] = 0x60
	return out, true, nil
}

// abiReader reads zero-padded 32-byte words out of solidity ABI input,
// mirroring the FEVM's ValueReader (reads past the end yield zeroes).
type abiReader []byte

func (r abiReader) word(i uint64) uint256.Int {
	var w uint256.Int
	b, _ := r.bytesAt(i*evmWordSize, evmWordSize)
	w.SetBytes(b)
	return w
}

// bytesAt returns n bytes at off, zero-padded when the input is short.
// ok is false only when the request is absurdly large.
func (r abiReader) bytesAt(off, n uint64) ([]byte, bool) {
	if n > uint64(len(r))+evmWordSize && n > 1<<20 {
		return nil, false
	}
	out := make([]byte, n)
	if off >= uint64(len(r)) {
		return out, true
	}
	copy(out, r[off:])
	return out, true
}

// lenAt reads the u32 length word at off (a solidity `bytes` header).
func (r abiReader) lenAt(off uint64) (uint64, bool) {
	b, ok := r.bytesAt(off, evmWordSize)
	if !ok {
		return 0, false
	}
	var w uint256.Int
	w.SetBytes(b)
	n, over := w.Uint64WithOverflow()
	if over || n > 1<<20 {
		return 0, false
	}
	return n, true
}

// maskedIDAddress builds the eth form of an ID address:
// 0xff || 11 zero bytes || be64(id).
func maskedIDAddress(id uint64) Address {
	var a Address
	a[0] = 0xff
	binary.BigEndian.PutUint64(a[12:], id)
	return a
}

// ethAddrFromFilecoinBytes resolves the raw byte form of a Filecoin
// address (Address::from_bytes) to its eth form, for the two protocols
// that need no state lookup:
//
//   - ID (protocol 0)        -> masked-ID address
//   - delegated (protocol 4) -> the f410 subaddress, when the namespace is
//     the EAM (10) and the subaddress is 20 bytes
//
// f1 / f2 / f3 addresses need an init-actor lookup we do not do here, so
// they report false and the caller falls back.
func ethAddrFromFilecoinBytes(b []byte) (Address, bool) {
	var out Address
	if len(b) < 2 {
		return out, false
	}
	switch b[0] {
	case 0: // ID
		id, n := binary.Uvarint(b[1:])
		if n <= 0 || n != len(b)-1 {
			return out, false
		}
		return maskedIDAddress(id), true
	case 4: // delegated
		ns, n := binary.Uvarint(b[1:])
		if n <= 0 {
			return out, false
		}
		sub := b[1+n:]
		if ns != 10 || len(sub) != 20 {
			return out, false
		}
		copy(out[:], sub)
		return out, true
	}
	return out, false
}

var secp256k1N = func() uint256.Int {
	var n uint256.Int
	_ = n.SetFromHex("0xfffffffffffffffffffffffffffffffebaaedce6af48a03bbfd25e8cd0364141")
	return n
}()

// ecrecover implements precompile 0x01 as the FEVM does: input is read as
// hash(32) | v(32) | r(32) | s(32), zero-padded when short; v must be 27
// or 28 (as a full word), r and s in [1, N). Any failure yields empty
// output (the call itself still succeeds). Output is the recovered address
// left-padded to 32 bytes.
func ecrecover(input []byte) []byte {
	var buf [128]byte
	copy(buf[:], input)
	var v, r, s uint256.Int
	v.SetBytes(buf[32:64])
	r.SetBytes(buf[64:96])
	s.SetBytes(buf[96:128])
	if !v.IsUint64() || (v.Uint64() != 27 && v.Uint64() != 28) {
		return nil
	}
	if r.IsZero() || !r.Lt(&secp256k1N) || s.IsZero() || !s.Lt(&secp256k1N) {
		return nil
	}
	// decred compact signature: [27 + recid] || r || s (uncompressed key).
	sig := make([]byte, 65)
	sig[0] = byte(v.Uint64())
	copy(sig[1:33], buf[64:96])
	copy(sig[33:65], buf[96:128])
	pub, _, err := decdsa.RecoverCompact(sig, buf[0:32])
	if err != nil {
		return nil
	}
	return pubkeyToWord(pub)
}

func pubkeyToWord(pub *secp256k1.PublicKey) []byte {
	unc := pub.SerializeUncompressed()
	h := keccak256(unc[1:])
	out := make([]byte, 32)
	copy(out[12:], h[12:])
	return out
}
