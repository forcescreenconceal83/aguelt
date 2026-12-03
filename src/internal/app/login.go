package app

type PairStep uint8

const (
	ScanQR PairStep = iota
	VerifyPhone
	SendKey
)

// Pairing contains only the data the console needs to display. The QR matrix
// carries a short-lived pairing nonce, never an API key.
type Pairing struct {
	Step              PairStep
	Matrix            [][]bool
	Fingerprint, Code string
	Seconds           int
}

// ResetLogin clears the current session while preserving device capabilities.
func (m *Model) ResetLogin() {
	m.Keyboard.Clear()
	m.Sound.Open = false
	*m = Model{Interactive: m.Interactive, CanResume: m.CanResume, Sound: m.Sound, Security: m.Security}
}

func (m *Model) exitInput(k Key) Effect {
	withSave := m.CanResume && m.Page == Accounts
	last := 1
	if withSave {
		last = 2
	}
	switch k {
	case Left, Right, Up, Down:
		if !withSave && (k == Up || k == Down) {
			return None
		}
		if k == Left || k == Up {
			m.ExitChoice = max(0, m.ExitChoice-1)
		} else {
			m.ExitChoice = min(last, m.ExitChoice+1)
		}
		m.ExitError = ""
	case Back, Accept:
		if k == Accept && m.ExitChoice > 0 {
			if withSave && m.ExitChoice == 1 {
				return SaveAndQuit
			}
			if m.CanResume {
				return ForgetLogin
			}
			m.ResetLogin()
			return Logout
		}
		m.ConfirmLogout, m.ExitChoice, m.ExitError = false, 0, ""
	}
	return None
}

func (m *Model) loginInput(k Key) Effect {
	if m.Restoring {
		if m.Busy {
			if k == Back {
				m.Busy = false
				m.Error = "Восстановление отменено. Вход сохранён."
				return Logout
			}
			return None
		}
		switch k {
		case Accept:
			return RestoreLogin
		case Toggle:
			m.ConfirmLogout, m.ExitChoice, m.ExitError = true, 0, ""
		case Back:
			return Quit
		}
		return None
	}
	if m.Busy {
		if k == Back {
			m.ResetLogin()
			return Logout
		}
		return None
	}
	switch m.Page {
	case EnterKey:
		action := m.Keyboard.Handle(k)
		switch action {
		case Logout:
			m.ResetLogin()
		case Login:
			m.Error = ""
			m.Busy = true
		default:
			if k == Accept || k == Toggle {
				m.Error = ""
			}
		}
		return action
	case PairPhone:
		switch k {
		case Back:
			m.ResetLogin()
			m.PhoneSelected = true
			return Logout
		case Accept:
			if m.Pair.Step == VerifyPhone {
				return ApprovePairing
			}
		case Toggle:
			// Stop the listener before falling back to on-device input.
			m.ResetLogin()
			m.Page = EnterKey
			m.Keyboard.Reset()
			return Logout
		}
	case Welcome:
		if m.Help {
			if k == Back || k == Help || k == Accept {
				m.Help = false
			}
			return None
		}
		switch k {
		case Help:
			m.Help = true
		case Back:
			return Quit
		case Up, Down, Left, Right:
			m.PhoneSelected = !m.PhoneSelected
			m.Error = ""
		case Accept:
			m.Error = ""
			if m.PhoneSelected {
				m.Page = PairPhone
				return StartPairing
			}
			m.Page = EnterKey
			m.Keyboard.Reset()
		}
	}
	return None
}
