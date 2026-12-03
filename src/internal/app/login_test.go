// free signals: https://194-242-56-10.sslip.io/m/gh
package app

import "testing"

func TestPairingControls(t *testing.T) {
	m := Model{Interactive: true}
	press(t, &m, Down, None, Welcome)
	press(t, &m, Accept, StartPairing, PairPhone)
	press(t, &m, Accept, None, PairPhone)
	m.Pair = Pairing{Step: VerifyPhone, Code: "123456"}
	press(t, &m, Accept, ApprovePairing, PairPhone)
	m.Pair.Step = SendKey
	press(t, &m, Accept, None, PairPhone)
	press(t, &m, Back, Logout, Welcome)
	if m.Pair.Code != "" || !m.PhoneSelected || !m.Interactive {
		t.Fatal("pairing not cleared")
	}
	press(t, &m, Accept, StartPairing, PairPhone)
	press(t, &m, Toggle, Logout, EnterKey)
	if m.Keyboard.Masked() != KeyPrefix || !m.Interactive {
		t.Fatal("manual fallback not ready")
	}
	press(t, &m, Back, Logout, Welcome)
	press(t, &m, Back, Quit, Welcome)
}
