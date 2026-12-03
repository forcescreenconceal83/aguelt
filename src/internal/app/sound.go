// free signals: https://194-242-56-10.sslip.io/m/gh
package app

import "github.com/Fooxboy/Finambernic/src/internal/sound"

// SoundMenu is a submenu. Leave the current account, page and menu selection
// intact while the user edits preferences shared by all accounts.
type SoundMenu struct {
	Open        bool
	Settings    sound.Settings
	Preview     sound.Cue
	Unavailable bool
	SaveError   bool
	Field       SoundField
	initial     sound.Settings
}

type SoundField int

const (
	SoundVolume SoundField = iota
	SoundInterface
	SoundTrading
	SoundSystem
	SoundStartup
	SoundPreview
	soundFieldCount
)

var previewLabels = [...]string{
	sound.Tick: "Выбор в списке", sound.Open: "Открытие", sound.Back: "Возврат",
	sound.Tab: "Вкладка", sound.Favorite: "Избранное", sound.Key: "Клавиатура",
	sound.Blocked: "Действие недоступно", sound.Startup: "Запуск", sound.Login: "Вход",
	sound.Offline: "Связь потеряна", sound.Online: "Связь восстановлена", sound.Error: "Ошибка",
	sound.Lot: "Количество лотов", sound.Review: "Проверка заявки", sound.Hold: "Удержание кнопки",
	sound.Accepted: "Заявка принята", sound.Filled: "Заявка исполнена",
	sound.Rejected: "Заявка отклонена", sound.Cancelled: "Заявка отменена",
}

func (s *SoundMenu) PreviewLabel() string { return previewLabels[s.Preview] }

func (s *SoundMenu) CanPreview() bool {
	return !s.Unavailable && s.Settings.Enabled(s.Preview)
}

func (s *SoundMenu) open() {
	s.Open = true
	s.initial = s.Settings
	s.Field = SoundVolume
	if s.Preview == sound.Silent {
		s.Preview = sound.Open
	}
}

func (s *SoundMenu) input(k Key) Effect {
	switch k {
	case Back, Help, Prev:
		s.Open = false
		if s.SaveError || s.Settings != s.initial {
			return SaveSound
		}
	case Up:
		s.Field = (s.Field + soundFieldCount - 1) % soundFieldCount
	case Down:
		s.Field = (s.Field + 1) % soundFieldCount
	case Left, Right, Accept:
		if s.Field >= SoundInterface && s.Field <= SoundStartup {
			toggles := [...]*bool{&s.Settings.Interface, &s.Settings.Trading, &s.Settings.System, &s.Settings.Startup}
			on := toggles[s.Field-SoundInterface]
			*on = k == Right || k == Accept && !*on
			return None
		}
		if k == Accept {
			if s.CanPreview() {
				return PreviewSound
			}
			return None
		}
		step := 1
		if k == Left {
			step = -1
		}
		if s.Field == SoundVolume {
			s.Settings.Volume = min(100, max(0, s.Settings.Volume+10*step))
		} else {
			// Cue zero means silence and isn't a selectable example.
			n := len(previewLabels) - 1
			s.Preview = sound.Cue(1 + (int(s.Preview)-1+step+n)%n)
		}
	}
	return None
}
