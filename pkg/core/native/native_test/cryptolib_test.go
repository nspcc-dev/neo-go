package native_test

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	bls12381 "github.com/consensys/gnark-crypto/ecc/bls12-381"
	"github.com/consensys/gnark-crypto/ecc/bls12-381/fr"
	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/core/native"
	"github.com/nspcc-dev/neo-go/pkg/core/native/nativenames"
	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
	"github.com/nspcc-dev/neo-go/pkg/io"
	"github.com/nspcc-dev/neo-go/pkg/neotest"
	"github.com/nspcc-dev/neo-go/pkg/neotest/chain"
	"github.com/nspcc-dev/neo-go/pkg/smartcontract/callflag"
	"github.com/nspcc-dev/neo-go/pkg/vm/emit"
	"github.com/nspcc-dev/neo-go/pkg/vm/opcode"
	"github.com/nspcc-dev/neo-go/pkg/vm/stackitem"
	"github.com/stretchr/testify/require"
)

// A set of points taken from the reference implementation for compatibility tests.
var (
	g1           []byte
	g2           []byte
	gt           []byte
	notG1, notG2 []byte
)

func init() {
	g1, _ = hex.DecodeString("97f1d3a73197d7942695638c4fa9ac0fc3688c4f9774b905a14e3a3f171bac586c55e83ff97a1aeffb3af00adb22c6bb")
	g2, _ = hex.DecodeString("93e02b6052719f607dacd3a088274f65596bd0d09920b61ab5da61bbdc7f5049334cf11213945d57e5ac7d055d042b7e024aa2b2f08f0a91260805272dc51051c6e47ad4fa403b02b4510b647ae3d1770bac0326a805bbefd48056c8c121bdb8")
	gt, _ = hex.DecodeString("0f41e58663bf08cf068672cbd01a7ec73baca4d72ca93544deff686bfd6df543d48eaa24afe47e1efde449383b67663104c581234d086a9902249b64728ffd21a189e87935a954051c7cdba7b3872629a4fafc05066245cb9108f0242d0fe3ef03350f55a7aefcd3c31b4fcb6ce5771cc6a0e9786ab5973320c806ad360829107ba810c5a09ffdd9be2291a0c25a99a211b8b424cd48bf38fcef68083b0b0ec5c81a93b330ee1a677d0d15ff7b984e8978ef48881e32fac91b93b47333e2ba5706fba23eb7c5af0d9f80940ca771b6ffd5857baaf222eb95a7d2809d61bfe02e1bfd1b68ff02f0b8102ae1c2d5d5ab1a19f26337d205fb469cd6bd15c3d5a04dc88784fbb3d0b2dbdea54d43b2b73f2cbb12d58386a8703e0f948226e47ee89d018107154f25a764bd3c79937a45b84546da634b8f6be14a8061e55cceba478b23f7dacaa35c8ca78beae9624045b4b601b2f522473d171391125ba84dc4007cfbf2f8da752f7c74185203fcca589ac719c34dffbbaad8431dad1c1fb597aaa5193502b86edb8857c273fa075a50512937e0794e1e65a7617c90d8bd66065b1fffe51d7a579973b1315021ec3c19934f1368bb445c7c2d209703f239689ce34c0378a68e72a6b3b216da0e22a5031b54ddff57309396b38c881c4c849ec23e87089a1c5b46e5110b86750ec6a532348868a84045483c92b7af5af689452eafabf1a8943e50439f1d59882a98eaa0170f1250ebd871fc0a92a7b2d83168d0d727272d441befa15c503dd8e90ce98db3e7b6d194f60839c508a84305aaca1789b6")
	notG1, _ = hex.DecodeString("8123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	notG2, _ = hex.DecodeString("8123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
}

func newCryptolibClient(t *testing.T) *neotest.ContractInvoker {
	return newNativeClient(t, nativenames.CryptoLib)
}

type serializable interface {
	Bytes() []byte
}

func TestCryptolib_TestG1_Compat(t *testing.T) {
	c := newCryptolibClient(t)
	cryptoInvoker := c.WithSigners(c.Committee)

	// Use testinvoke because the return value of this method is InteropInterface.
	stack, err := cryptoInvoker.TestInvoke(t, "bls12381Deserialize", g1)
	require.NoError(t, err)
	require.Equal(t, 1, stack.Len())
	itm := stack.Pop().Item()
	require.Equal(t, stackitem.InteropT, itm.Type())
	actual, ok := itm.(*stackitem.Interop).Value().(serializable)
	require.True(t, ok)
	arr := actual.Bytes() // the G1Affine result in compressed form.
	// Expected value is taken from the reference test.
	require.Equal(t, "97f1d3a73197d7942695638c4fa9ac0fc3688c4f9774b905a14e3a3f171bac586c55e83ff97a1aeffb3af00adb22c6bb",
		hex.EncodeToString(arr[:]))
}

func TestCryptolib_BLSDeserializationOfIncorrect(t *testing.T) {
	c := newCryptolibClient(t)
	cryptoInvoker := c.WithSigners(c.Committee)

	_, err := cryptoInvoker.TestInvoke(t, "bls12381Deserialize", make([]byte, 42))
	require.ErrorContains(t, err, "invalid bls12381 point length")
}

func TestCryptolib_TestG2_Compat(t *testing.T) {
	c := newCryptolibClient(t)
	cryptoInvoker := c.WithSigners(c.Committee)

	// Use testinvoke because the return value of this method is InteropInterface.
	stack, err := cryptoInvoker.TestInvoke(t, "bls12381Deserialize", g2)
	require.NoError(t, err)
	require.Equal(t, 1, stack.Len())
	itm := stack.Pop().Item()
	require.Equal(t, stackitem.InteropT, itm.Type())
	actual, ok := itm.(*stackitem.Interop).Value().(serializable)
	require.True(t, ok)
	arr := actual.Bytes() // the result G2Affine in compressed form.
	// Expected value is taken from the reference test.
	require.Equal(t, "93e02b6052719f607dacd3a088274f65596bd0d09920b61ab5da61bbdc7f5049334cf11213945d57e5ac7d055d042b7e024aa2b2f08f0a91260805272dc51051c6e47ad4fa403b02b4510b647ae3d1770bac0326a805bbefd48056c8c121bdb8",
		hex.EncodeToString(arr[:]))
}

func TestCryptolib_TestNotG1_Compat(t *testing.T) {
	c := newCryptolibClient(t)
	cryptoInvoker := c.WithSigners(c.Committee)

	cryptoInvoker.InvokeFail(t, "failed to decode bls12381 G1Affine point: invalid point: subgroup check failed", "bls12381Deserialize", notG1)
}

func TestCryptolib_TestNotG2_Compat(t *testing.T) {
	c := newCryptolibClient(t)
	cryptoInvoker := c.WithSigners(c.Committee)

	cryptoInvoker.InvokeFail(t, "failed to decode bls12381 G2Affine point: invalid point: subgroup check failed", "bls12381Deserialize", notG2)
}

func TestCryptolib_TestBls12381Add_Compat(t *testing.T) {
	c := newCryptolibClient(t)

	script := io.NewBufBinWriter()
	emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, gt)
	emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, gt)
	emit.Opcodes(script.BinWriter, opcode.PUSH2, opcode.PACK)
	emit.AppCallNoArgs(script.BinWriter, c.Hash, "bls12381Add", callflag.All)

	stack, err := c.TestInvokeScript(t, script.Bytes(), c.Signers)
	require.NoError(t, err)
	require.Equal(t, 1, stack.Len())
	itm := stack.Pop().Item()
	require.Equal(t, stackitem.InteropT, itm.Type())
	actual, ok := itm.(*stackitem.Interop).Value().(serializable)
	require.True(t, ok)
	arr := actual.Bytes()
	// Expected GT value is taken from the reference test.
	require.Equal(t, strings.ToLower("079AB7B345EB23C944C957A36A6B74C37537163D4CBF73BAD9751DE1DD9C68EF72CB21447E259880F72A871C3EDA1B0C017F1C95CF79B22B459599EA57E613E00CB75E35DE1F837814A93B443C54241015AC9761F8FB20A44512FF5CFC04AC7F0F6B8B52B2B5D0661CBF232820A257B8C5594309C01C2A45E64C6A7142301E4FB36E6E16B5A85BD2E437599D103C3ACE06D8046C6B3424C4CD2D72CE98D279F2290A28A87E8664CB0040580D0C485F34DF45267F8C215DCBCD862787AB555C7E113286DEE21C9C63A458898BEB35914DC8DAAAC453441E7114B21AF7B5F47D559879D477CF2A9CBD5B40C86BECD071280900410BB2751D0A6AF0FE175DCF9D864ECAAC463C6218745B543F9E06289922434EE446030923A3E4C4473B4E3B1914081ABD33A78D31EB8D4C1BB3BAAB0529BB7BAF1103D848B4CEAD1A8E0AA7A7B260FBE79C67DBE41CA4D65BA8A54A72B61692A61CE5F4D7A093B2C46AA4BCA6C4A66CF873D405EBC9C35D8AA639763720177B23BEFFAF522D5E41D3C5310EA3331409CEBEF9EF393AA00F2AC64673675521E8FC8FDDAF90976E607E62A740AC59C3DDDF95A6DE4FBA15BEB30C43D4E3F803A3734DBEB064BF4BC4A03F945A4921E49D04AB8D45FD753A28B8FA082616B4B17BBCB685E455FF3BF8F60C3BD32A0C185EF728CF41A1B7B700B7E445F0B372BC29E370BC227D443C70AE9DBCF73FEE8ACEDBD317A286A53266562D817269C004FB0F149DD925D2C590A960936763E519C2B62E14C7759F96672CD852194325904197B0B19C6B528AB33566946AF39B"),
		hex.EncodeToString(arr[:]))
}

func TestKeccak256_Compat(t *testing.T) {
	c := newCryptolibClient(t)

	in := []byte("Keccak")

	expected := "868c016b666c7d3698636ee1bd023f3f065621514ab61bf26f062c175fdbe7f2"

	script := io.NewBufBinWriter()
	emit.AppCall(script.BinWriter, c.Hash, "keccak256", callflag.All, in)
	stack, err := c.TestInvokeScript(t, script.Bytes(), c.Signers)

	require.NoError(t, err)
	require.Equal(t, 1, stack.Len())
	itm := stack.Pop().Item()
	require.Equal(t, stackitem.ByteArrayT, itm.Type())
	actual := hex.EncodeToString(itm.Value().([]byte))
	require.Equal(t, expected, actual)
}

func TestCryptolib_TestBls12381Mul_Compat(t *testing.T) {
	c := newCryptolibClient(t)

	check := func(t *testing.T, neg bool, expected string) {
		data := make([]byte, fr.Bytes)
		data[0] = 0x03
		script := io.NewBufBinWriter()
		if neg {
			emit.Opcodes(script.BinWriter, opcode.PUSHT)
		} else {
			emit.Opcodes(script.BinWriter, opcode.PUSHF)
		}
		emit.Bytes(script.BinWriter, data)
		emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, gt)
		emit.Opcodes(script.BinWriter, opcode.PUSH3, opcode.PACK)
		emit.AppCallNoArgs(script.BinWriter, c.Hash, "bls12381Mul", callflag.All)

		stack, err := c.TestInvokeScript(t, script.Bytes(), c.Signers)
		require.NoError(t, err)
		require.Equal(t, 1, stack.Len())
		itm := stack.Pop().Item()
		require.Equal(t, stackitem.InteropT, itm.Type())
		actual, ok := itm.(*stackitem.Interop).Value().(serializable)
		require.True(t, ok)
		arr := actual.Bytes()
		// Expected GT value is taken from the reference test.
		require.Equal(t, strings.ToLower(expected), hex.EncodeToString(arr[:]))
	}
	check(t, false, "18B2DB6B3286BAEA116CCAD8F5554D170A69B329A6DE5B24C50B8834965242001A1C58089FD872B211ACD3263897FA660B117248D69D8AC745283A3E6A4CCEC607F6CF7CEDEE919575D4B7C8AE14C36001F76BE5FCA50ADC296EF8DF4926FA7F0B55A75F255FE61FC2DA7CFFE56ADC8775AAAB54C50D0C4952AD919D90FB0EB221C41ABB9F2352A11BE2D7F176ABE41E0E30AFB34FC2CE16136DE66900D92068F30011E9882C0A56E7E7B30F08442BE9E58D093E1888151136259D059FB539210D635BC491D5244A16CA28FDCF10546EC0F7104D3A419DDC081BA30ECB0CD2289010C2D385946229B7A9735ADC82736914FE61AD26C6C38B787775DE3B939105DE055F8D7004358272A0823F6F1787A7ABB6C3C59C8C9CBD1674AC900512632818CDD273F0D38833C07467EAF77743B70C924D43975D3821D47110A358757F926FCF970660FBDD74EF15D93B81E3AA290C78F59CBC6ED0C1E0DCBADFD11A73EB7137850D29EFEB6FA321330D0CF70F5C7F6B004BCF86AC99125F8FECF83157930BEC2AF89F8B378C6D7F63B0A07B3651F5207A84F62CEE929D574DA154EBE795D519B661086F069C9F061BA3B53DC4910EA1614C87B114E2F9EF328AC94E93D00440B412D5AE5A3C396D52D26C0CDF2156EBD3D3F60EA500C42120A7CE1F7EF80F15323118956B17C09E80E96ED4E1572461D604CDE2533330C684F86680406B1D3EE830CBAFE6D29C9A0A2F41E03E26095B713EB7E782144DB1EC6B53047FCB606B7B665B3DD1F52E95FCF2AE59C4AB159C3F98468C0A43C36C022B548189B6")
	check(t, true, "014E367F06F92BB039AEDCDD4DF65FC05A0D985B4CA6B79AA2254A6C605EB424048FA7F6117B8D4DA8522CD9C767B0450EEF9FA162E25BD305F36D77D8FEDE115C807C0805968129F15C1AD8489C32C41CB49418B4AEF52390900720B6D8B02C0EAB6A8B1420007A88412AB65DE0D04FEECCA0302E7806761483410365B5E771FCE7E5431230AD5E9E1C280E8953C68D0BD06236E9BD188437ADC14D42728C6E7177399B6B5908687F491F91EE6CCA3A391EF6C098CBEAEE83D962FA604A718A0C9DB625A7AAC25034517EB8743B5868A3803B37B94374E35F152F922BA423FB8E9B3D2B2BBF9DD602558CA5237D37420502B03D12B9230ED2A431D807B81BD18671EBF78380DD3CF490506187996E7C72F53C3914C76342A38A536FFAED478318CDD273F0D38833C07467EAF77743B70C924D43975D3821D47110A358757F926FCF970660FBDD74EF15D93B81E3AA290C78F59CBC6ED0C1E0DCBADFD11A73EB7137850D29EFEB6FA321330D0CF70F5C7F6B004BCF86AC99125F8FECF83157930BEC2AF89F8B378C6D7F63B0A07B3651F5207A84F62CEE929D574DA154EBE795D519B661086F069C9F061BA3B53DC4910EA1614C87B114E2F9EF328AC94E93D00440B412D5AE5A3C396D52D26C0CDF2156EBD3D3F60EA500C42120A7CE1F7EF80F15323118956B17C09E80E96ED4E1572461D604CDE2533330C684F86680406B1D3EE830CBAFE6D29C9A0A2F41E03E26095B713EB7E782144DB1EC6B53047FCB606B7B665B3DD1F52E95FCF2AE59C4AB159C3F98468C0A43C36C022B548189B6")
}

func TestCryptolib_TestBls12381Pairing_Compat(t *testing.T) {
	c := newCryptolibClient(t)

	script := io.NewBufBinWriter()
	emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, g2)
	emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, g1)
	emit.Opcodes(script.BinWriter, opcode.PUSH2, opcode.PACK)
	emit.AppCallNoArgs(script.BinWriter, c.Hash, "bls12381Pairing", callflag.All)

	stack, err := c.TestInvokeScript(t, script.Bytes(), c.Signers)
	require.NoError(t, err)
	require.Equal(t, 1, stack.Len())
	itm := stack.Pop().Item()
	require.Equal(t, stackitem.InteropT, itm.Type())
	actual, ok := itm.(*stackitem.Interop).Value().(serializable)
	require.True(t, ok)
	arr := actual.Bytes()
	// Expected GT value is taken from the reference test.
	require.Equal(t, strings.ToLower("0F41E58663BF08CF068672CBD01A7EC73BACA4D72CA93544DEFF686BFD6DF543D48EAA24AFE47E1EFDE449383B67663104C581234D086A9902249B64728FFD21A189E87935A954051C7CDBA7B3872629A4FAFC05066245CB9108F0242D0FE3EF03350F55A7AEFCD3C31B4FCB6CE5771CC6A0E9786AB5973320C806AD360829107BA810C5A09FFDD9BE2291A0C25A99A211B8B424CD48BF38FCEF68083B0B0EC5C81A93B330EE1A677D0D15FF7B984E8978EF48881E32FAC91B93B47333E2BA5706FBA23EB7C5AF0D9F80940CA771B6FFD5857BAAF222EB95A7D2809D61BFE02E1BFD1B68FF02F0B8102AE1C2D5D5AB1A19F26337D205FB469CD6BD15C3D5A04DC88784FBB3D0B2DBDEA54D43B2B73F2CBB12D58386A8703E0F948226E47EE89D018107154F25A764BD3C79937A45B84546DA634B8F6BE14A8061E55CCEBA478B23F7DACAA35C8CA78BEAE9624045B4B601B2F522473D171391125BA84DC4007CFBF2F8DA752F7C74185203FCCA589AC719C34DFFBBAAD8431DAD1C1FB597AAA5193502B86EDB8857C273FA075A50512937E0794E1E65A7617C90D8BD66065B1FFFE51D7A579973B1315021EC3C19934F1368BB445C7C2D209703F239689CE34C0378A68E72A6B3B216DA0E22A5031B54DDFF57309396B38C881C4C849EC23E87089A1C5B46E5110B86750EC6A532348868A84045483C92B7AF5AF689452EAFABF1A8943E50439F1D59882A98EAA0170F1250EBD871FC0A92A7B2D83168D0D727272D441BEFA15C503DD8E90CE98DB3E7B6D194F60839C508A84305AACA1789B6"),
		hex.EncodeToString(arr[:]))
}

func TestCryptolib_TestBls12381Equal_Compat(t *testing.T) {
	c := newCryptolibClient(t)

	script := io.NewBufBinWriter()
	emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, g1)
	emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, g1)
	emit.Opcodes(script.BinWriter, opcode.PUSH2, opcode.PACK)
	emit.AppCallNoArgs(script.BinWriter, c.Hash, "bls12381Equal", callflag.All)

	stack, err := c.TestInvokeScript(t, script.Bytes(), c.Signers)
	require.NoError(t, err)
	require.Equal(t, 1, stack.Len())
	itm := stack.Pop().Item()
	require.Equal(t, stackitem.BooleanT, itm.Type())
	require.True(t, itm.Value().(bool))
}

// pointType represents one of the BLS12-381 point types and is used for tests only.
type pointType byte

const (
	g1JacP pointType = iota
	g2JacP
	gtP
)

// Data used for this test are generated by C# library and taken from the reference
// tests.
func TestCryptolib_TestBls12381Mul_CompatCustom(t *testing.T) {
	tcs := []struct {
		name        string
		point       string    // serialized hex-encoded point representation.
		mul         string    // serialized hex-encoded Scalar multiplier representation.
		neg         bool      // whether Scalar must be negative.
		expectedTyp pointType // point type of the expected result.
		expected    string    // serialized hex-encoded result of (point * mul) multiplication taken from the reference implementation.
	}{
		{
			name:        "GT mul by positive scalar",
			point:       "14fd52fe9bfd08bbe23fcdf1d3bc5390c62e75a8786a72f8a343123a30a7c5f8d18508a21a2bf902f4db2c068913bc1c130e7ce13260d601c89ee717acfd3d4e1d80f409dd2a5c38b176f0b64d3d0a224c502717270dfecf2b825ac24608215c0d7fcfdf3c1552ada42b7e0521bc2e7389436660c352ecbf2eedf30b77b6b501df302399e6240473af47abe56fc974780c214542fcc0cf10e3001fa5e82d398f6ba1ddd1ccdf133bfd75e033eae50aec66bd5e884b8c74d4c1c6ac7c01278ac5164a54600cb2e24fec168f82542fbf98234dbb9ddf06503dc3c497da88b73db584ba19e685b1b398b51f40160e6c8f0917b4a68dedcc04674e5f5739cf0d845ba801263f712ed4ddda59c1d9909148e3f28124ae770682c9b19233bf0bcfa00d05bfe708d381b066b83a883ba8251ce2ea6772cbde51e1322d82b2c8a026a2153f4822e20cb69b8b05003ee74e09cb481728d688caa8a671f90b55488e272f48c7c5ae32526d3635a5343eb02640358d9ac445c76a5d8f52f653bbaee04ba5ce03c68b88c25be6fd3611cc21c9968e4f87e541beeccc5170b8696a439bb666ad8a6608ab30ebc7dfe56eaf0dd9ab8439171a6e4e0d608e6e6c8ac5ddcf8d6d2a950d06051e6b6c4d3feb6dc8dac2acadd345cadfb890454a2101a112f7471f0e001701f60f3d4352c4d388c0f198854908c0e939719709c1b3f82d2a25cc7156a3838bc141e041c259849326fbd0839f15cea6a78b89349dcd1c03695a74e72d3657af4ee2cf267337bc96363ef4a1c5d5d7a673cc3a3c1a1350043f99537d62",
			mul:         "8463159bd9a1d1e1fd815172177ec24c0c291353ed88b3d1838fd9d63b1efd0b",
			neg:         false,
			expectedTyp: gtP,
			expected:    "03dc980ce0c037634816f9fc1edb2e1807e38a51f838e3a684f195d6c52c41d6a8a5b64d57d3fda507bebe3bd4b661af0e4f7c46754b373c955982b4d64a24838cbc010d04b6ceb499bf411d114dab77eaf70f96ab66c2868dcd63706b602b07010c487fc16c90b61e1c2ad33c31c8f3fc86d114a59b127ac584640f149f3597102c55dd1ed8a305a10c052c0a724e570fc079e410123735a6144ccd88d9e4e91d7b889f80b18a1741eacd6f244fce3cf57795e619b6648b9238053b4b8e4ed6115c905fbcb61525370667ff43144e12b700662a7344ac1af97f11d09779ca6865973f95ff318b42ff00df7c6eb958160947a0ab6cb25534af51ce1f0b076907c6eb5ce0760bd7670cab8814cc3308766eb6e52b5427dbf85d6424990fd3354515ab880358bc55075a08f36b855694c02ee0bd63adefe235ba4ee41dc600a1cae950c1dc760bf7b1edd8712e9e90eebb19de705e29f4feb870129441bd4b9e91c3d37e60c12fa79a5b1e4132ba9498044e6fbf2de37e4dd88b4e9095b46f122019e73a561ba3967b32813c3ec74b8e1b6ab619eeab698e6638114cb29ca9c3d353192db3d392fee2b4dfdfd36b13db440534dd754417cffcd470f4d4cfdcb6d7896181c27b8b30622d7a4ca0a05a7ea67ca011cab07738235b115bbd330239691487d2de5d679a8cad2fe5c7fff16b0b0f3f929619c8005289c3d7ffe5bcd5ea19651bfc9366682a2790cab45ee9a98815bb7e58dc666e2209cd9d700546cf181ceb43fe719243930984b696b0d18d4cd1f5d960e149a2b753b1396e4f8f3b16",
		},
		{
			name:        "GT mul by positive scalar",
			point:       "0e0c651ff4a57adebab1fa41aa8d1e53d1cf6a6cc554282a24bb460ea0dc169d3ede8b5a93a331698f3926d273a729aa18788543413f43ada55a6a7505e3514f0db7e14d58311c3211962a350bcf908b3af90fbae31ff536fe542328ad25cd3e044a796200c8a8ead7edbc3a8a37209c5d37433ca7d8b0e644d7aac9726b524c41fef1cf0d546c252d795dffc445ddee07041f57c4c9a673bd314294e280ab61390731c09ad904bdd7b8c087d0ce857ea86e78f2d98e75d9b5e377e5751d67cf1717cbce31bc7ea6df95132549bf6d284a68005c53228127671afa54ecfd4c5c4debc437c4c6d9b9aeeee8b4159a5691128c6dc68b309fd822b14f3ce8ff390bd6834d30147e8ab2edc59d0d7b14cc13c79e6eed5fd6cae1795ba3760345d59c0c585f79c900902515e3e95938d9929ad8310e71fc7fd54be9c7529f244af40dadaca0b3bd8afd911f24b261079de48b161dd8f340d42bd84e717275193a0375d9e10fbe048bbea30abd64d3fe085c15b9be192f7baaa0b3a9658bcbb4292a0c0149beb30e54b065a75df45e5da77583f4471e3454cea90a00b5a9a224c15e2ebe01f0ab8aa86591c1012c618d41fdce07ecfcaddc8dc408b7176b79d8711a4161a56f41a5be6714cbcaa70e53387ab049826ac9e636640bc6da919e52f86f3209572b62d9bfd48bd2b5ef217932237b90a70d40167623d0f25a73b753e3214310bc5b6e017aebc1a9ca0c8067a97da6162c70cc754f1b2ac3b05ba834712758c8de4641ef09237edf588989182ab3047ee42da2b840fd3633fa0f34d46ad961",
			mul:         "06c93a0ebbc8b5cd3af798b8f72442a67aa885b395452a08e48ec80b4e9f1b3f",
			neg:         false,
			expectedTyp: gtP,
			expected:    "0d6d91f120ab61e14a3163601ce584f053f1de9dc0a548b6fbf37a776ec7b6ce6b866e8c8b0fc0ac8d32a9a9747c98bf0e6aee5bddd058313958bfc3ac1ed75284628f92bb9b99fee101e1bee9d74bad7812287ea76bdbe07f20ff9998d6e9f016689be1cfc4337433644a679945d5c34a6d4dd984c56d6c28428438268b385cb1d86f69b0377b18f9b084e1d0b6596213233d559a1b5caaba38be853f667fc3b1f9f2c4c9020584502ff5f370b0aba7768a1a4ca4328bc3c7be2bc9c3949f5e16fd3bfc16b11da41b7393e56e777640b000db15b6e6192e5c59dfece90c6fc0b6071fdeef7061974b5e967c5b88b1db09f7c92077c16f56aff9e9627f5e09928e965daee17d05ef3fdc0c502b649db473b5b2bba867d829b04d32cfeab7387614190b265382378f75e4e085a5537d4f200fe56b74b7c52c5546b30d51862e1ac1f60eba157880090a42ea9b0295529f134c1fc90f19a4c20dc0be105b07e0c67218b2f5619a66d8d770d539658eb74c255743e5847bc437fef3077d0a6c4f17198d63cf17e6957f2ad9449269af009635697e92254a3f67be9b8760fd9f974826a1829fedb4cf66968b7c63b0c88c510da12e6d52255256757afa03ad29b5c1624292ef7eb463eb4bc81ac7426f36db3fe1513bdd31bc138bfe903bbb0c5207001335f708c16cea15ef6b77c3215326a779e927b8c2081b15adffe71ba75164e376665533c5bb59373b27dbe93a0a0e1796d821a1b9ff01846446c5ad53064cb9b941f97aa870285395e1a44c9f6e5144ea5a0cf57b9fdd962a5ec3ff1f72fe",
		},
		{
			name:        "GT mul by positive scalar",
			point:       "0e0c651ff4a57adebab1fa41aa8d1e53d1cf6a6cc554282a24bb460ea0dc169d3ede8b5a93a331698f3926d273a729aa18788543413f43ada55a6a7505e3514f0db7e14d58311c3211962a350bcf908b3af90fbae31ff536fe542328ad25cd3e044a796200c8a8ead7edbc3a8a37209c5d37433ca7d8b0e644d7aac9726b524c41fef1cf0d546c252d795dffc445ddee07041f57c4c9a673bd314294e280ab61390731c09ad904bdd7b8c087d0ce857ea86e78f2d98e75d9b5e377e5751d67cf1717cbce31bc7ea6df95132549bf6d284a68005c53228127671afa54ecfd4c5c4debc437c4c6d9b9aeeee8b4159a5691128c6dc68b309fd822b14f3ce8ff390bd6834d30147e8ab2edc59d0d7b14cc13c79e6eed5fd6cae1795ba3760345d59c0c585f79c900902515e3e95938d9929ad8310e71fc7fd54be9c7529f244af40dadaca0b3bd8afd911f24b261079de48b161dd8f340d42bd84e717275193a0375d9e10fbe048bbea30abd64d3fe085c15b9be192f7baaa0b3a9658bcbb4292a0c0149beb30e54b065a75df45e5da77583f4471e3454cea90a00b5a9a224c15e2ebe01f0ab8aa86591c1012c618d41fdce07ecfcaddc8dc408b7176b79d8711a4161a56f41a5be6714cbcaa70e53387ab049826ac9e636640bc6da919e52f86f3209572b62d9bfd48bd2b5ef217932237b90a70d40167623d0f25a73b753e3214310bc5b6e017aebc1a9ca0c8067a97da6162c70cc754f1b2ac3b05ba834712758c8de4641ef09237edf588989182ab3047ee42da2b840fd3633fa0f34d46ad961",
			mul:         "b0010000000000005e0000000000000071f30400000000006d9189c813000000",
			neg:         false,
			expectedTyp: gtP,
			expected:    "0919ad29cdbe0b6bbd636fbe3c8930a1b959e5aa37294a6cc7d018e2776580768bb98bf91ce1bc97f2e6fa647e7dad7b15db564645d2e4868129ed414b7e369e831b8ff93997a22b6ca0e2ba288783f535aed4b44cf3e952897db1536da18a120a70da2b9dd901bd12a5a7047d3b6346ba1aea53b642b7355a91f957687fccd840ef24af100d0ada6b49e35183456ec30b505098526b975477b6ca0273d3a841c85e4a8319b950e76ec217a4f939844baa6b875a4046a30c618636fe9b25c620030f31044f883789945c2bcb75d7d4099b2bc97665e75c1bee27bc3864e7e5e2ccb57a9da0b57be1a6aca217a6cfda090c4fd222f7b8cfdc32969da4fe8828a59ee1314546efdf99ef7ede1a42df6e7a126fe83b4c41b5e70a56bd9ab499f7e80e27a08884be05f1d2a527417fc6e30448333c0724463bf92d722ef5fd6f06949e294e6f941976d24c856038b55a2ec200d14d958a688f23b572993bd0f18cbbc20defe88e423b262c552dcc4d9f63ad78e85efbcea9449f81f39e1a887eb79b07056bb5a672444e240660617ba7a40985a622c687c1d05c12cee7b086abfc5f39a83a5ad7638ee559f710013b772d4207924687cb30100bcd4e8c83c9fa19dce7785bf3ae7681a0968fd9661c990e2dace05902dceeed65aacf51a04e72f0fd04858ea70fb72f2a3807dc1839a385d85b536abfd3ec76d4931b3bc5ec4d90e2ebc0342567c9507abdfafa602fc6983f13f20eb26b4169dc3908109fe3c1887db4be8f30edad989dc8caa234f9818ac488b110ad30a30f769277168650b6910e",
		},
		{
			name:        "GT mul by negative scalar",
			point:       "0bdbfc3b68e7067630a1908de2ce15e1890d57b855ffc2ee0fe765293581c304d0507254fd9921d8ff4bff3185b1e8ae017091a6b9e243c3108b4302f30e2f4cb452c4574d23d06942cf915fb0b64c3546aa0bfbba5182dc42b63ebd09cd950f06ebf85ff360032e63d5422fed5969b80ed4abaf58d29317d9cf8e5a55744993ffc0ccc586a187c63f9c47d4b41870aa0fd73e13a4f7d3b072407a3bfa6539f8d56856542b17326ab77833df274e61a41c237a6dbf20a333698a675fded6ab1a114891795eabbedcb81590ff9bfb4b23b66c8b8376a69cf58511c80f3ac83d52c0c950be8c30d01108479f232d8e4e8919d869dc85db0b9d6ccf40eb8f8ab08e43a910c341737a55e751fa4a097ee82c5ac83d38c543d957bd9850af16039d1a00c96575d2ee24e9990b3401153446aa6593d3afb6ce7ca57d6432b8dda31aaa1a08834ad38deae5a807d11663adc5c20ae7227a2cbb7917d1489175b89ed1ba415e4fc55b7d0a286caf2f5f40b0dd39cdd8fc8c271d8a7ae952fe6ece5f7c1019bfab0167af86314a73bfa37fd16bc6edff6d9ee75610a4eec1818c668ef9f509b1cdd54542e73dc0e343a4fd6e3bb618540c1d060b60b63b645a895105425eb813b08b6ac91be3145da04040f2a45ffcf06e96b685519fca93b0f15238dc0e030c2199127ba82fa8a193f5f01ae24270e9669923653db38cae711d68169aa25df51a8915f3f8219892f4f5e67d550b00910011685017dcc1777a9d48689ce590d57c1fc942d49cfad0ed7efc0169a95d7e7378af26bafb90d1619bcdab64cd",
			mul:         "688e58217305c1fd2fe0637cbd8e7414d4d0a2113314eb05592f97930d23b34d",
			neg:         true,
			expectedTyp: gtP,
			expected:    "056fdc84f044148950c0b7c4c0613f5710fcaeb1b023b9d8f814dc39d48702db70ce41aa276566960e37237f22b086b017b9ed0e264e2b7872c8a7affb8b9f847a528d092a038dab4ac58d3a33d30e2e5078b5e39ebb7441c56ae7556b63ecd6139ed9be1c5eb9f987cc704c913c1e23d44d2e04377347f6c471edc40cdb2cd4e32c396194363cd21ceff9bedbd164a41050e701012f0456383210f8054e76c0906e3f37e10d4a3d6342e79e39d566ea785b385bb692cddbd6c16456dfabf19f0f84c27ec4bce096af0369ac070747cd89d97bc287afe5ed5e495ed2d743adbd8eec47df6c3a69628e803e23d824845800e44a8d874756a7541128892e55e9df1d1fe0583ef967db6740617a9ff50766866c0fa631aed8639cd0c13d3d6f6f210b340ee315caec4cc31c916d651db5e002e259fca081fb605258ccf692d786bd5bb45a054c4d8498ac2a7fa241870df60ba0fd8a2b063740af11e7530db1e758a8e2858a443104b8337e18c083035768a0e93126f116bb9c50c8cebe30e0ceaa0c0b53eb2b6a1f96b34b6cc36f3417edda184e19ae1790d255337f14315323e1d2d7382b344bdc0b6b2cfab5837c24c916640ca351539d5459389a9c7f9b0d79e04e4a8392e0c2495dcecf7d48b10c7043825b7c6709108d81856ebf98385f0d099e6521714c48b8eb5d2e97665375175f47c57d427d35a9dc44064a99d1c079028e36d34540baba947333ab3c8976b801ea48578159f041e740ea5bf73c1de3c1043a6e03311d0f2463b72694249ccc5d603e4a93cfd8a6713fb0470383c23f",
		},
		{
			name:        "GT mul by zero scalar",
			point:       "176ec726aa447f1791e69fc70a71103c84b17385094ef06a9a0235ac7241f6635377f55ad486c216c8701d61ea2ace3e05ca1605f238dc8f29f868b795e45645c6f7ff8d9d8ffd77b5e149b0325c2a8f24dde40e80a3381ae72a9a1104ef02d70af7cf8f2fe6ff38961b352b0fde6f8536424fc9aa5805b8e12313bdfc01d5c1db1c0a37654c307fbd252c265dcbfc040ee5605ffd6ac20aab15b0343e47831f4157a20ecedd7350d2cf070c0c7d423786fd97aa7236b99f4462fb23e173528815bf2cf3ccbfc38303fa8154d70ee5e1e3158cbb14d5c87a773cbe948a5cfec2763c5e7129940906920aed344453b0f801760fd3eac8e254ce8e0ae4edd30c914bea9e2935acd4a6a9d42d185a9a6e786c8e462b769b2112423f6591b093347718897438ba918b9e4525888194b20ee17709f7dea319cfd053bb1c222783340326953fd3763eb6feaaa4d1458ee6ca001818ad88222a97e43a71dca8d2abaef70657b9ff7b94ca422d0c50ddb4265fa35514ed534217ce2f0219c6985ec2827a0ee1dc17940926551072d693d89e36e6d14162f414b52587e5612ed4a562c9ac15df9d5fa68ccf61d52fea64b2f5d7a600e0a8fa735105bc9a2ecb69b6d9161e55a4ccdc2285164c6846fa5bdc106d1e0693ebd5fe86432e5e88c55f0159ec3217332c8492332dfbd93970f002a6a05f23484e081f38815785e766779c843765d58b2444295a87939ad7f8fa4c11e8530a62426063c9a57cf3481a00372e443dc014fd6ef4723dd4636105d7ce7b96c4b2b3b641c3a2b6e0fa9be6187e5bfaf9",
			mul:         "0000000000000000000000000000000000000000000000000000000000000000",
			neg:         false,
			expectedTyp: gtP,
			expected:    "000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000001",
		},
		{
			name:        "G1Affine mul by positive scalar",
			point:       "a1f9855f7670a63e4c80d64dfe6ddedc2ed2bfaebae27e4da82d71ba474987a39808e8921d3df97df6e5d4b979234de8",
			mul:         "8463159bd9a1d1e1fd815172177ec24c0c291353ed88b3d1838fd9d63b1efd0b",
			neg:         false,
			expectedTyp: g1JacP,
			expected:    "ae85e3e2d677c9e3424ed79b5a7554262c3d6849202b84d2e7024e4b1f2e9dd3f7cf20b807a9f2a67d87e47e9e94d361",
		},
		{
			name:        "G1Affine mul by negative scalar",
			point:       "a1f9855f7670a63e4c80d64dfe6ddedc2ed2bfaebae27e4da82d71ba474987a39808e8921d3df97df6e5d4b979234de8",
			mul:         "8463159bd9a1d1e1fd815172177ec24c0c291353ed88b3d1838fd9d63b1efd0b",
			neg:         true,
			expectedTyp: g1JacP,
			expected:    "8e85e3e2d677c9e3424ed79b5a7554262c3d6849202b84d2e7024e4b1f2e9dd3f7cf20b807a9f2a67d87e47e9e94d361",
		},
		{
			name:        "G1Affine mul by zero scalar",
			point:       "a1f9855f7670a63e4c80d64dfe6ddedc2ed2bfaebae27e4da82d71ba474987a39808e8921d3df97df6e5d4b979234de8",
			mul:         "0000000000000000000000000000000000000000000000000000000000000000",
			neg:         false,
			expectedTyp: g1JacP,
			expected:    "c00000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000",
		},
		{
			name:        "G2Affine mul by positive scalar",
			point:       "a41e586fdd58d39616fea921a855e65417a5732809afc35e28466e3acaeed3d53dd4b97ca398b2f29bf6bbcaca026a6609a42bdeaaeef42813ae225e35c23c61c293e6ecb6759048fb76ac648ba3bc49f0fcf62f73fca38cdc5e7fa5bf511365",
			mul:         "cbfffe3e37e53e31306addde1a1725641fbe88cd047ee7477966c44a3f764b47",
			neg:         false,
			expectedTyp: g2JacP,
			expected:    "88ae9bba988e854877c66dfb7ff84aa5e107861aa51d1a2a8dac2414d716a7e219bc4b0239e4b12d2182f57b5eea82830639f2e6713098ae8d4b4c3942f366614bac35c91c83ecb57fa90fe03094aca1ecd3555a7a6fdfa2417b5bb06917732e",
		},
		{
			name:        "G2Affine mul by negative scalar",
			point:       "a41e586fdd58d39616fea921a855e65417a5732809afc35e28466e3acaeed3d53dd4b97ca398b2f29bf6bbcaca026a6609a42bdeaaeef42813ae225e35c23c61c293e6ecb6759048fb76ac648ba3bc49f0fcf62f73fca38cdc5e7fa5bf511365",
			mul:         "cbfffe3e37e53e31306addde1a1725641fbe88cd047ee7477966c44a3f764b47",
			neg:         true,
			expectedTyp: g2JacP,
			expected:    "a8ae9bba988e854877c66dfb7ff84aa5e107861aa51d1a2a8dac2414d716a7e219bc4b0239e4b12d2182f57b5eea82830639f2e6713098ae8d4b4c3942f366614bac35c91c83ecb57fa90fe03094aca1ecd3555a7a6fdfa2417b5bb06917732e",
		},
		{
			name:        "G2Affine mul by zero scalar",
			point:       "a41e586fdd58d39616fea921a855e65417a5732809afc35e28466e3acaeed3d53dd4b97ca398b2f29bf6bbcaca026a6609a42bdeaaeef42813ae225e35c23c61c293e6ecb6759048fb76ac648ba3bc49f0fcf62f73fca38cdc5e7fa5bf511365",
			mul:         "0000000000000000000000000000000000000000000000000000000000000000",
			neg:         false,
			expectedTyp: g2JacP,
			expected:    "c00000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000",
		},
	}
	c := newCryptolibClient(t)

	check := func(t *testing.T, resTyp pointType, gt string, mul string, neg bool, expected string) {
		gtBytes, err := hex.DecodeString(gt)
		require.NoError(t, err)
		mulBytes, err := hex.DecodeString(mul)
		require.NoError(t, err)
		script := io.NewBufBinWriter()
		if neg {
			emit.Opcodes(script.BinWriter, opcode.PUSHT)
		} else {
			emit.Opcodes(script.BinWriter, opcode.PUSHF)
		}
		emit.Bytes(script.BinWriter, mulBytes)
		emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, gtBytes)
		emit.Opcodes(script.BinWriter, opcode.PUSH3, opcode.PACK)
		emit.AppCallNoArgs(script.BinWriter, c.Hash, "bls12381Mul", callflag.All)

		stack, err := c.TestInvokeScript(t, script.Bytes(), c.Signers)
		require.NoError(t, err)
		require.Equal(t, 1, stack.Len())
		itm := stack.Pop().Item()
		require.Equal(t, stackitem.InteropT, itm.Type())
		p, ok := itm.(*stackitem.Interop).Value().(serializable)
		require.True(t, ok)
		arr := p.Bytes()
		actual := arr[:]
		require.Equal(t, strings.ToLower(expected), hex.EncodeToString(actual))
	}

	for i, tc := range tcs {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			check(t, tc.expectedTyp,
				tc.point,
				tc.mul,
				tc.neg,
				tc.expected)
		})
	}
}

func TestCryptolib_Bls12381PointsEQUAL_DUP(t *testing.T) {
	c := newCryptolibClient(t)

	check := func(t *testing.T, point string) {
		bytes, err := hex.DecodeString(point)
		require.NoError(t, err)
		script := io.NewBufBinWriter()
		emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, bytes)
		emit.Opcodes(script.BinWriter, opcode.DUP, opcode.EQUAL)

		c.InvokeScriptCheckHALT(t, script.Bytes(), c.Signers, stackitem.NewBool(true))
	}
	t.Run("GT", func(t *testing.T) {
		check(t, "14fd52fe9bfd08bbe23fcdf1d3bc5390c62e75a8786a72f8a343123a30a7c5f8d18508a21a2bf902f4db2c068913bc1c130e7ce13260d601c89ee717acfd3d4e1d80f409dd2a5c38b176f0b64d3d0a224c502717270dfecf2b825ac24608215c0d7fcfdf3c1552ada42b7e0521bc2e7389436660c352ecbf2eedf30b77b6b501df302399e6240473af47abe56fc974780c214542fcc0cf10e3001fa5e82d398f6ba1ddd1ccdf133bfd75e033eae50aec66bd5e884b8c74d4c1c6ac7c01278ac5164a54600cb2e24fec168f82542fbf98234dbb9ddf06503dc3c497da88b73db584ba19e685b1b398b51f40160e6c8f0917b4a68dedcc04674e5f5739cf0d845ba801263f712ed4ddda59c1d9909148e3f28124ae770682c9b19233bf0bcfa00d05bfe708d381b066b83a883ba8251ce2ea6772cbde51e1322d82b2c8a026a2153f4822e20cb69b8b05003ee74e09cb481728d688caa8a671f90b55488e272f48c7c5ae32526d3635a5343eb02640358d9ac445c76a5d8f52f653bbaee04ba5ce03c68b88c25be6fd3611cc21c9968e4f87e541beeccc5170b8696a439bb666ad8a6608ab30ebc7dfe56eaf0dd9ab8439171a6e4e0d608e6e6c8ac5ddcf8d6d2a950d06051e6b6c4d3feb6dc8dac2acadd345cadfb890454a2101a112f7471f0e001701f60f3d4352c4d388c0f198854908c0e939719709c1b3f82d2a25cc7156a3838bc141e041c259849326fbd0839f15cea6a78b89349dcd1c03695a74e72d3657af4ee2cf267337bc96363ef4a1c5d5d7a673cc3a3c1a1350043f99537d62")
	})
	t.Run("G1", func(t *testing.T) {
		check(t, "a1f9855f7670a63e4c80d64dfe6ddedc2ed2bfaebae27e4da82d71ba474987a39808e8921d3df97df6e5d4b979234de8")
	})
	t.Run("G2", func(t *testing.T) {
		check(t, "a41e586fdd58d39616fea921a855e65417a5732809afc35e28466e3acaeed3d53dd4b97ca398b2f29bf6bbcaca026a6609a42bdeaaeef42813ae225e35c23c61c293e6ecb6759048fb76ac648ba3bc49f0fcf62f73fca38cdc5e7fa5bf511365")
	})
}

func TestCryptolib_Bls12381PointsEQUAL(t *testing.T) {
	c := newCryptolibClient(t)

	check := func(t *testing.T, point1, point2 string, expected bool) {
		bytes1, err := hex.DecodeString(point1)
		require.NoError(t, err)
		bytes2, err := hex.DecodeString(point2)
		require.NoError(t, err)
		script := io.NewBufBinWriter()
		emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, bytes1)
		emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, bytes2)
		emit.Opcodes(script.BinWriter, opcode.EQUAL)

		c.InvokeScriptCheckHALT(t, script.Bytes(), c.Signers, stackitem.NewBool(expected))
	}
	t.Run("GT true", func(t *testing.T) {
		check(t, "14fd52fe9bfd08bbe23fcdf1d3bc5390c62e75a8786a72f8a343123a30a7c5f8d18508a21a2bf902f4db2c068913bc1c130e7ce13260d601c89ee717acfd3d4e1d80f409dd2a5c38b176f0b64d3d0a224c502717270dfecf2b825ac24608215c0d7fcfdf3c1552ada42b7e0521bc2e7389436660c352ecbf2eedf30b77b6b501df302399e6240473af47abe56fc974780c214542fcc0cf10e3001fa5e82d398f6ba1ddd1ccdf133bfd75e033eae50aec66bd5e884b8c74d4c1c6ac7c01278ac5164a54600cb2e24fec168f82542fbf98234dbb9ddf06503dc3c497da88b73db584ba19e685b1b398b51f40160e6c8f0917b4a68dedcc04674e5f5739cf0d845ba801263f712ed4ddda59c1d9909148e3f28124ae770682c9b19233bf0bcfa00d05bfe708d381b066b83a883ba8251ce2ea6772cbde51e1322d82b2c8a026a2153f4822e20cb69b8b05003ee74e09cb481728d688caa8a671f90b55488e272f48c7c5ae32526d3635a5343eb02640358d9ac445c76a5d8f52f653bbaee04ba5ce03c68b88c25be6fd3611cc21c9968e4f87e541beeccc5170b8696a439bb666ad8a6608ab30ebc7dfe56eaf0dd9ab8439171a6e4e0d608e6e6c8ac5ddcf8d6d2a950d06051e6b6c4d3feb6dc8dac2acadd345cadfb890454a2101a112f7471f0e001701f60f3d4352c4d388c0f198854908c0e939719709c1b3f82d2a25cc7156a3838bc141e041c259849326fbd0839f15cea6a78b89349dcd1c03695a74e72d3657af4ee2cf267337bc96363ef4a1c5d5d7a673cc3a3c1a1350043f99537d62",
			"14fd52fe9bfd08bbe23fcdf1d3bc5390c62e75a8786a72f8a343123a30a7c5f8d18508a21a2bf902f4db2c068913bc1c130e7ce13260d601c89ee717acfd3d4e1d80f409dd2a5c38b176f0b64d3d0a224c502717270dfecf2b825ac24608215c0d7fcfdf3c1552ada42b7e0521bc2e7389436660c352ecbf2eedf30b77b6b501df302399e6240473af47abe56fc974780c214542fcc0cf10e3001fa5e82d398f6ba1ddd1ccdf133bfd75e033eae50aec66bd5e884b8c74d4c1c6ac7c01278ac5164a54600cb2e24fec168f82542fbf98234dbb9ddf06503dc3c497da88b73db584ba19e685b1b398b51f40160e6c8f0917b4a68dedcc04674e5f5739cf0d845ba801263f712ed4ddda59c1d9909148e3f28124ae770682c9b19233bf0bcfa00d05bfe708d381b066b83a883ba8251ce2ea6772cbde51e1322d82b2c8a026a2153f4822e20cb69b8b05003ee74e09cb481728d688caa8a671f90b55488e272f48c7c5ae32526d3635a5343eb02640358d9ac445c76a5d8f52f653bbaee04ba5ce03c68b88c25be6fd3611cc21c9968e4f87e541beeccc5170b8696a439bb666ad8a6608ab30ebc7dfe56eaf0dd9ab8439171a6e4e0d608e6e6c8ac5ddcf8d6d2a950d06051e6b6c4d3feb6dc8dac2acadd345cadfb890454a2101a112f7471f0e001701f60f3d4352c4d388c0f198854908c0e939719709c1b3f82d2a25cc7156a3838bc141e041c259849326fbd0839f15cea6a78b89349dcd1c03695a74e72d3657af4ee2cf267337bc96363ef4a1c5d5d7a673cc3a3c1a1350043f99537d62",
			true)
	})
	t.Run("GT false", func(t *testing.T) {
		check(t, "14fd52fe9bfd08bbe23fcdf1d3bc5390c62e75a8786a72f8a343123a30a7c5f8d18508a21a2bf902f4db2c068913bc1c130e7ce13260d601c89ee717acfd3d4e1d80f409dd2a5c38b176f0b64d3d0a224c502717270dfecf2b825ac24608215c0d7fcfdf3c1552ada42b7e0521bc2e7389436660c352ecbf2eedf30b77b6b501df302399e6240473af47abe56fc974780c214542fcc0cf10e3001fa5e82d398f6ba1ddd1ccdf133bfd75e033eae50aec66bd5e884b8c74d4c1c6ac7c01278ac5164a54600cb2e24fec168f82542fbf98234dbb9ddf06503dc3c497da88b73db584ba19e685b1b398b51f40160e6c8f0917b4a68dedcc04674e5f5739cf0d845ba801263f712ed4ddda59c1d9909148e3f28124ae770682c9b19233bf0bcfa00d05bfe708d381b066b83a883ba8251ce2ea6772cbde51e1322d82b2c8a026a2153f4822e20cb69b8b05003ee74e09cb481728d688caa8a671f90b55488e272f48c7c5ae32526d3635a5343eb02640358d9ac445c76a5d8f52f653bbaee04ba5ce03c68b88c25be6fd3611cc21c9968e4f87e541beeccc5170b8696a439bb666ad8a6608ab30ebc7dfe56eaf0dd9ab8439171a6e4e0d608e6e6c8ac5ddcf8d6d2a950d06051e6b6c4d3feb6dc8dac2acadd345cadfb890454a2101a112f7471f0e001701f60f3d4352c4d388c0f198854908c0e939719709c1b3f82d2a25cc7156a3838bc141e041c259849326fbd0839f15cea6a78b89349dcd1c03695a74e72d3657af4ee2cf267337bc96363ef4a1c5d5d7a673cc3a3c1a1350043f99537d62",
			hex.EncodeToString(gt),
			false)
	})
	t.Run("G1 true", func(t *testing.T) {
		check(t, "a1f9855f7670a63e4c80d64dfe6ddedc2ed2bfaebae27e4da82d71ba474987a39808e8921d3df97df6e5d4b979234de8",
			"a1f9855f7670a63e4c80d64dfe6ddedc2ed2bfaebae27e4da82d71ba474987a39808e8921d3df97df6e5d4b979234de8",
			true)
	})
	t.Run("G1 false", func(t *testing.T) {
		check(t, "a1f9855f7670a63e4c80d64dfe6ddedc2ed2bfaebae27e4da82d71ba474987a39808e8921d3df97df6e5d4b979234de8",
			hex.EncodeToString(g1),
			false)
	})
	t.Run("G2 true", func(t *testing.T) {
		check(t, "a41e586fdd58d39616fea921a855e65417a5732809afc35e28466e3acaeed3d53dd4b97ca398b2f29bf6bbcaca026a6609a42bdeaaeef42813ae225e35c23c61c293e6ecb6759048fb76ac648ba3bc49f0fcf62f73fca38cdc5e7fa5bf511365",
			"a41e586fdd58d39616fea921a855e65417a5732809afc35e28466e3acaeed3d53dd4b97ca398b2f29bf6bbcaca026a6609a42bdeaaeef42813ae225e35c23c61c293e6ecb6759048fb76ac648ba3bc49f0fcf62f73fca38cdc5e7fa5bf511365",
			true)
	})
	t.Run("G2 false", func(t *testing.T) {
		check(t, "a41e586fdd58d39616fea921a855e65417a5732809afc35e28466e3acaeed3d53dd4b97ca398b2f29bf6bbcaca026a6609a42bdeaaeef42813ae225e35c23c61c293e6ecb6759048fb76ac648ba3bc49f0fcf62f73fca38cdc5e7fa5bf511365",
			hex.EncodeToString(g2),
			false)
	})
}

// TestCryptolib_Bls12381Deserialize_Compat checks canonical and non-canonical encodings
// of G2 identity point, ref. https://github.com/neo-project/neo/pull/4838. C#
// node accepts canonical G2 identity starting from Iara, NeoGo always did, so
// the behaviour doesn't depend on Iara.
func TestCryptolib_Bls12381Deserialize_Compat(t *testing.T) {
	identity := make([]byte, bls12381.SizeOfG2AffineCompressed)
	identity[0] = 0xc0
	nonzeroX := slices.Clone(identity)
	nonzeroX[len(nonzeroX)-1] = 1
	sortFlag := slices.Clone(identity)
	sortFlag[0] = 0xe0

	check := func(t *testing.T, enableIara bool) {
		c := newCustomNativeClient(t, nativenames.CryptoLib, func(cfg *config.Blockchain) {
			cfg.Hardforks = map[string]uint32{
				config.HFHuyao.String(): 0,
			}
		})
		if enableIara {
			c.ScheduleHardforks(t, map[config.Hardfork]uint32{
				config.HFIara: c.Chain.BlockHeight() + 2,
			})
			c.AddNewBlock(t)
		}
		require.Equal(t, enableIara, c.Chain.IsHardforkEnabled(new(config.HFIara), c.Chain.BlockHeight()+1))

		// Deserialize and serialize back.
		script := io.NewBufBinWriter()
		emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, identity)
		emit.Opcodes(script.BinWriter, opcode.PUSH1, opcode.PACK)
		emit.AppCallNoArgs(script.BinWriter, c.Hash, "bls12381Serialize", callflag.All)
		c.InvokeScriptCheckHALT(t, script.Bytes(), c.Signers, stackitem.NewByteArray(identity))

		// Round-trip result is equal to the original point.
		script.Reset()
		emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, identity)
		emit.Opcodes(script.BinWriter, opcode.DUP, opcode.PUSH1, opcode.PACK)
		emit.AppCallNoArgs(script.BinWriter, c.Hash, "bls12381Serialize", callflag.All)
		emit.Opcodes(script.BinWriter, opcode.PUSH1, opcode.PACK)
		emit.AppCallNoArgs(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All)
		emit.Opcodes(script.BinWriter, opcode.PUSH2, opcode.PACK)
		emit.AppCallNoArgs(script.BinWriter, c.Hash, "bls12381Equal", callflag.All)
		c.InvokeScriptCheckHALT(t, script.Bytes(), c.Signers, stackitem.NewBool(true))

		// Non-canonical identity encodings are rejected.
		c.InvokeFail(t, "failed to decode bls12381 G2Affine point: invalid infinity point encoding", "bls12381Deserialize", nonzeroX)
		c.InvokeFail(t, "failed to decode bls12381 G2Affine point: invalid point encoding", "bls12381Deserialize", sortFlag)
	}

	t.Run("pre-Iara", func(t *testing.T) {
		check(t, false)
	})
	t.Run("post-Iara", func(t *testing.T) {
		check(t, true)
	})
}

func TestCryptolib_Bls12381Equal_GT(t *testing.T) {
	c := newCryptolibClient(t)

	script := io.NewBufBinWriter()
	emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, gt)
	emit.AppCall(script.BinWriter, c.Hash, "bls12381Deserialize", callflag.All, gt)
	emit.Opcodes(script.BinWriter, opcode.PUSH2, opcode.PACK)
	emit.AppCallNoArgs(script.BinWriter, c.Hash, "bls12381Equal", callflag.All)

	stack, err := c.TestInvokeScript(t, script.Bytes(), c.Signers)
	require.NoError(t, err)
	require.Equal(t, 1, stack.Len())
	itm := stack.Pop().Item()
	require.Equal(t, stackitem.BooleanT, itm.Type())
	require.True(t, itm.Value().(bool))
}

func TestVerifyGroth16Proof(t *testing.T) {
	bc, committee := chain.NewSingle(t)
	e := neotest.NewExecutor(t, bc, committee, committee)

	c := neotest.CompileFile(t, e.Validator.ScriptHash(), "../../../../examples/zkp/xor_compat/verify.go", "../../../../examples/zkp/xor_compat/verify.yml")
	e.DeployContract(t, c, nil)

	validatorInvoker := e.ValidatorInvoker(c.Hash)

	// These arguments are compressed representation of points provided in the original example:
	argA := []byte{130, 88, 157, 112, 250, 72, 149, 167, 140, 203, 82, 224, 80, 178, 25, 167, 81, 78, 135, 22, 195, 186, 98, 114, 127, 47, 79, 56, 198, 115, 4, 214, 73, 171, 97, 187, 13, 111, 1, 183, 215, 199, 12, 128, 78, 187, 113, 209}
	argB := []byte{167, 246, 242, 75, 174, 218, 111, 64, 63, 27, 36, 177, 240, 72, 121, 94, 39, 63, 55, 176, 199, 165, 152, 27, 179, 54, 3, 3, 9, 133, 97, 181, 16, 235, 109, 82, 127, 169, 66, 174, 106, 16, 71, 106, 131, 175, 30, 175, 13, 144, 171, 46, 215, 21, 184, 238, 78, 159, 15, 185, 177, 13, 48, 231, 51, 143, 203, 173, 213, 154, 160, 1, 242, 227, 2, 164, 124, 144, 199, 98, 167, 175, 122, 114, 102, 137, 12, 48, 84, 131, 0, 169, 158, 55, 128, 230}
	argC := []byte{128, 213, 12, 150, 48, 255, 49, 226, 134, 136, 162, 136, 138, 49, 33, 226, 130, 57, 233, 218, 189, 99, 250, 116, 33, 92, 163, 118, 177, 216, 143, 174, 221, 225, 73, 100, 94, 84, 243, 228, 142, 40, 246, 162, 241, 48, 175, 173}

	require.Equal(t, bls12381.SizeOfG1AffineCompressed, len(argA))
	require.Equal(t, bls12381.SizeOfG2AffineCompressed, len(argB))
	require.Equal(t, bls12381.SizeOfG1AffineCompressed, len(argC))

	// This example is constructed to prove that a&b=0 where a and b are private input.
	// The only public input we have is `0` from the right sight of this equation,
	// but we can't pass `0` as an integer value, because CryptoLib's `bls12381Mul`
	// operation that uses public witnesses requires LE bytes representation of the
	// field element.
	publicWitness := make([]byte, fr.Bytes)

	// Verify.
	validatorInvoker.Invoke(t, true, "verifyProof", argA, argB, argC, []any{publicWitness})
}

// TestCryptoLib_VerifyWithED25519_Compat is a C# node compatibility test, ref.
// https://github.com/Jim8y/neo/blob/4d4f883027e9d29b99b466635e1c1a4ec47d8d08/tests/Neo.UnitTests/SmartContract/Native/UT_CryptoLib.cs#L916
func TestCryptoLib_VerifyWithED25519_Compat(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.CryptoLib, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFEchidna.String(): uint32(0),
		}
	})
	committeeInvoker := c.WithSigners(c.Committee)
	pub, err := hex.DecodeString("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a")
	require.NoError(t, err)
	msg := []byte{}
	sig, err := hex.DecodeString("e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b")
	require.NoError(t, err)

	committeeInvoker.Invoke(t, true, "verifyWithEd25519", msg, pub, sig)
}

// TestCryptoLib_RecoverSecp256K1_Compat is a C# node compatibility test, ref.
// https://github.com/neo-project/neo/blob/76a968b6620f6cdaba461f482f9e84bd3a5953ac/tests/Neo.UnitTests/Cryptography/UT_Crypto.cs#L97.
func TestCryptoLib_RecoverSecp256K1_Compat(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.CryptoLib, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFEchidna.String(): uint32(0),
		}
	})
	committeeInvoker := c.WithSigners(c.Committee)

	type testCase struct {
		msgH     string
		sig      string
		expected string
	}
	for _, tc := range []testCase{
		{
			msgH:     "586052916fb6f746e1d417766cceffbe1baf95579bab67ad49addaaa6e798862",
			sig:      "4e0ea79d4a476276e4b067facdec7460d2c98c8a65326a6e5c998fd7c65061140e45aea5034af973410e65cf97651b3f2b976e3fc79c6a93065ed7cb69a2ab5a01",
			expected: "02dbf1f4092deb3cfd4246b2011f7b24840bc5dbedae02f28471ce5b3bfbf06e71",
		},
		{
			msgH:     "586052916fb6f746e1d417766cceffbe1baf95579bab67ad49addaaa6e798862",
			sig:      "4e0ea79d4a476276e4b067facdec7460d2c98c8a65326a6e5c998fd7c65061140e45aea5034af973410e65cf97651b3f2b976e3fc79c6a93065ed7cb69a2ab5a1c",
			expected: "02dbf1f4092deb3cfd4246b2011f7b24840bc5dbedae02f28471ce5b3bfbf06e71",
		},
		{
			msgH:     "c36d0ecf4bfd178835c97aae7585f6a87de7dfa23cc927944f99a8d60feff68b",
			sig:      "f25b86e1d8a11d72475b3ed273b0781c7d7f6f9e1dae0dd5d3ee9b84f3fab89163d9c4e1391de077244583e9a6e3d8e8e1f236a3bf5963735353b93b1a3ba93500",
			expected: "03414549fd05bfb7803ae507ff86b99becd36f8d66037a7f5ba612792841d42eb9",
		},
		{
			msgH:     "c36d0ecf4bfd178835c97aae7585f6a87de7dfa23cc927944f99a8d60feff68b",
			sig:      "f25b86e1d8a11d72475b3ed273b0781c7d7f6f9e1dae0dd5d3ee9b84f3fab89163d9c4e1391de077244583e9a6e3d8e8e1f236a3bf5963735353b93b1a3ba9351b",
			expected: "03414549fd05bfb7803ae507ff86b99becd36f8d66037a7f5ba612792841d42eb9",
		},
	} {
		msgH, err := hex.DecodeString(tc.msgH)
		require.NoError(t, err)
		sig, err := hex.DecodeString(tc.sig)
		require.NoError(t, err)
		expected, err := hex.DecodeString(tc.expected)
		require.NoError(t, err)
		committeeInvoker.Invoke(t, expected, "recoverSecp256K1", msgH, sig)
	}
	for _, tc := range []testCase{
		{
			// Wrong recId (01 + 31 "compressed" offset).
			msgH: "586052916fb6f746e1d417766cceffbe1baf95579bab67ad49addaaa6e798862",
			sig:  "4e0ea79d4a476276e4b067facdec7460d2c98c8a65326a6e5c998fd7c65061140e45aea5034af973410e65cf97651b3f2b976e3fc79c6a93065ed7cb69a2ab5a20",
		},
		{
			// Wrong recId (01->02).
			msgH: "586052916fb6f746e1d417766cceffbe1baf95579bab67ad49addaaa6e798862",
			sig:  "4e0ea79d4a476276e4b067facdec7460d2c98c8a65326a6e5c998fd7c65061140e45aea5034af973410e65cf97651b3f2b976e3fc79c6a93065ed7cb69a2ab5a02",
		},
		{
			// Wrong signature (byte 0 changed).
			msgH: "586052916fb6f746e1d417766cceffbe1baf95579bab67ad49addaaa6e798862",
			sig:  "ff0ea79d4a476276e4b067facdec7460d2c98c8a65326a6e5c998fd7c65061140e45aea5034af973410e65cf97651b3f2b976e3fc79c6a93065ed7cb69a2ab5a01",
		},
		{
			// Wrong signature (zero S).
			msgH: "586052916fb6f746e1d417766cceffbe1baf95579bab67ad49addaaa6e798862",
			sig:  "4e0ea79d4a476276e4b067facdec7460d2c98c8a65326a6e5c998fd7c6506114000000000000000000000000000000000000000000000000000000000000000001",
		},
	} {
		msgH, err := hex.DecodeString(tc.msgH)
		require.NoError(t, err)
		sig, err := hex.DecodeString(tc.sig)
		require.NoError(t, err)
		committeeInvoker.Invoke(t, stackitem.Null{}, "recoverSecp256K1", msgH, sig)
	}

	// Check Huyao behaviour is not changed for NeoGo node wrt https://github.com/neo-project/neo/pull/4588
	// for signature with zero S.
	h, err := hex.DecodeString("586052916fb6f746e1d417766cceffbe1baf95579bab67ad49addaaa6e798862")
	require.NoError(t, err)
	sig, err := hex.DecodeString("4e0ea79d4a476276e4b067facdec7460d2c98c8a65326a6e5c998fd7c6506114000000000000000000000000000000000000000000000000000000000000000001")
	require.NoError(t, err)
	check := func(t *testing.T, huyaoH uint32) {
		c := newCustomNativeClient(t, nativenames.CryptoLib, func(cfg *config.Blockchain) {
			cfg.Hardforks = map[string]uint32{
				config.HFHuyao.String(): huyaoH,
			}
		})
		c.WithSigners(c.Committee).Invoke(t, stackitem.Null{}, "recoverSecp256K1", h, sig)
	}
	t.Run("pre-Huyao", func(t *testing.T) {
		check(t, 100)
	})
	t.Run("post-Huyao", func(t *testing.T) {
		check(t, 0)
	})
}

// TestCryptoLib_RecoverSecp256K1_EIP2098Compat is EIP-2098 compatibility test, ref.
// https://eips.ethereum.org/EIPS/eip-2098#test-cases and
// https://github.com/neo-project/neo/blob/76a968b6620f6cdaba461f482f9e84bd3a5953ac/tests/Neo.UnitTests/Cryptography/UT_Crypto.cs#L141.
func TestCryptoLib_RecoverSecp256K1_EIP2098Compat(t *testing.T) {
	c := newCustomNativeClient(t, nativenames.CryptoLib, func(cfg *config.Blockchain) {
		cfg.Hardforks = map[string]uint32{
			config.HFEchidna.String(): uint32(0),
		}
	})
	committeeInvoker := c.WithSigners(c.Committee)

	type testCase struct {
		msg            string
		priv           string
		sigR           string
		sigS           string
		sigV           byte
		sigYParityAndS string
	}
	for _, tc := range []testCase{
		{
			msg:            "Hello World",
			priv:           "1234567890123456789012345678901234567890123456789012345678901234",
			sigR:           "68a020a209d3d56c46f38cc50a33f704f4a9a10a59377f8dd762ac66910e9b90",
			sigS:           "7e865ad05c4035ab5792787d4a0297a43617ae897930a6fe4d822b8faea52064",
			sigV:           27,
			sigYParityAndS: "7e865ad05c4035ab5792787d4a0297a43617ae897930a6fe4d822b8faea52064",
		},
		{
			msg:            "It's a small(er) world",
			priv:           "1234567890123456789012345678901234567890123456789012345678901234",
			sigR:           "9328da16089fcba9bececa81663203989f2df5fe1faa6291a45381c81bd17f76",
			sigS:           "139c6d6b623b42da56557e5e734a43dc83345ddfadec52cbe24d0cc64f550793",
			sigV:           28,
			sigYParityAndS: "939c6d6b623b42da56557e5e734a43dc83345ddfadec52cbe24d0cc64f550793",
		},
	} {
		msg := append([]byte{0x19}, fmt.Appendf(nil, "Ethereum Signed Message:\n%d%s", len(tc.msg), tc.msg)...) // rules of Ethereum message hashing.
		msgH := native.Keccak256(msg)
		privBytes, err := hex.DecodeString(tc.priv)
		require.NoError(t, err)
		priv := secp256k1.PrivKeyFromBytes(privBytes)
		require.NotNil(t, priv)
		r, err := hex.DecodeString(tc.sigR)
		require.NoError(t, err)
		s, err := hex.DecodeString(tc.sigS)
		require.NoError(t, err)
		yParityAndS, err := hex.DecodeString(tc.sigYParityAndS)
		require.NoError(t, err)

		sigExpanded := make([]byte, 65)
		copy(sigExpanded, r)
		copy(sigExpanded[32:], s)
		sigExpanded[64] = tc.sigV

		sigCompact := make([]byte, 64)
		copy(sigCompact, r)
		copy(sigCompact[32:], yParityAndS)

		pubBytes := priv.PubKey().SerializeCompressed()

		committeeInvoker.Invoke(t, pubBytes, "recoverSecp256K1", msgH, sigExpanded)
		committeeInvoker.Invoke(t, pubBytes, "recoverSecp256K1", msgH, sigCompact)
	}
}

func TestCryptoLib_VerifyWithED25519_Gorgon(t *testing.T) {
	check := func(t *testing.T, gorgonH uint32) {
		c := newCustomNativeClient(t, nativenames.CryptoLib, func(cfg *config.Blockchain) {
			cfg.Hardforks = map[string]uint32{
				config.HFGorgon.String(): gorgonH,
			}
		})
		committeeInvoker := c.WithSigners(c.Committee)
		pub, err := hex.DecodeString("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a")
		require.NoError(t, err)
		msg := []byte{}

		if gorgonH > 0 {
			// Return false on invalid signature format before Gorgon.
			committeeInvoker.Invoke(t, false, "verifyWithEd25519", msg, pub, []byte{1, 2, 3})
		} else {
			// Panic on invalid signature format after Gorgon.
			committeeInvoker.InvokeFail(t, "invalid signature length: expected 64, got 3", "verifyWithEd25519", msg, pub, []byte{1, 2, 3})
		}
	}

	t.Run("pre-Gorgon", func(t *testing.T) {
		check(t, 100)
	})
	t.Run("post-Gorgon", func(t *testing.T) {
		check(t, 0)
	})
}

func TestCryptoLib_VerifyWithECDsa_Gorgon(t *testing.T) {
	pk, err := keys.NewPrivateKey()
	require.NoError(t, err)
	pub := pk.PublicKey().Bytes()
	msg := []byte{1, 2, 3}
	check := func(t *testing.T, gorgonH uint32) {
		c := newCustomNativeClient(t, nativenames.CryptoLib, func(cfg *config.Blockchain) {
			cfg.Hardforks = map[string]uint32{
				config.HFGorgon.String(): gorgonH,
			}
		})
		committeeInvoker := c.WithSigners(c.Committee)
		if gorgonH > 0 {
			// Return false on invalid signature format before Gorgon.
			committeeInvoker.Invoke(t, false, "verifyWithECDsa", msg, pub, []byte{1, 2, 3}, int(native.Secp256r1Sha256))
		} else {
			// Panic on invalid signature format after Gorgon.
			committeeInvoker.InvokeFail(t, "invalid signature length: expected 64, got 3", "verifyWithECDsa", msg, pub, []byte{1, 2, 3}, int(native.Secp256r1Sha256))
		}
	}

	t.Run("pre-Gorgon", func(t *testing.T) {
		check(t, 100)
	})
	t.Run("post-Gorgon", func(t *testing.T) {
		check(t, 0)
	})
}
