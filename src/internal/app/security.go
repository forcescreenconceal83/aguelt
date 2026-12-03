package app

type SecurityScreen uint8

const (
	SecurityNone SecurityScreen = iota
	SecurityOffer
	SecuritySettings
	SecurityCreate
	SecurityRepeat
	SecurityChange
	SecurityDisable
	SecurityLocked
	SecurityReset
	SecurityBroken
)

// Security contains only display state. Actual button sequences and their
// verifier stay out of the model, including its input and rendering snapshots.
type Security struct {
	Screen                                  SecurityScreen
	Enabled, Sleep, CanReset, Busy, Success bool
	IdleMinutes, Field, Count, Wait         int
	Message                                 string
}

func (s Security) Modal() bool {
	return s.Screen != SecurityNone && s.Screen != SecuritySettings
}

func (s *Security) open() {
	s.Screen, s.Field, s.Message, s.Success = SecuritySettings, 0, "", false
}

func (m *Model) securitySettingsInput(k Key) Effect {
	s := &m.Security
	s.Message, s.Success = "", false
	switch k {
	case Back, Help:
		s.Screen = SecurityNone
	case Next:
		s.Screen = SecurityNone
		m.Sound.open()
	case Up, Down:
		if s.Enabled {
			step := 1
			if k == Up {
				step = -1
			}
			s.Field = (s.Field + 4 + step) % 4
		}
	case Left, Right, Accept:
		switch {
		case s.Field == 0 && k == Accept:
			if s.Enabled {
				s.Screen = SecurityDisable
			} else {
				s.Screen = SecurityCreate
			}
		case !s.Enabled:
			return None
		case s.Field == 1 && k == Accept:
			s.Screen = SecurityChange
		case s.Field == 2:
			on := k == Right || k == Accept && !s.Sleep
			if on != s.Sleep {
				s.Sleep = on
				return SaveSecurity
			}
		case s.Field == 3:
			choices := [...]int{0, 1, 5, 15}
			for i, v := range choices {
				if v == s.IdleMinutes {
					if k == Left {
						i += len(choices) - 2
					}
					s.IdleMinutes = choices[(i+1)%len(choices)]
					return SaveSecurity
				}
			}
		}
	}
	return None
}

func (s Security) Entering() bool {
	switch s.Screen {
	case SecurityCreate, SecurityRepeat, SecurityChange, SecurityDisable, SecurityLocked:
		return true
	}
	return false
}
