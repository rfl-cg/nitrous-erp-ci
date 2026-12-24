package mensageria

import (
	"regexp"
	"time"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/token"
)

// regrasCanal são as regras de envio do canal (CH): horário de silêncio e tetos.
type regrasCanal struct {
	inicio, fim string // HH:MM; vazios = sem silêncio
	dia         int
	contato     int
	cobranca    bool
}

func regrasPadrao() regrasCanal { return regrasCanal{dia: 300, contato: 3} }

func (c *canalInterno) regras() regrasCanal { return c.reg }

var reHora = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// validarRegras confere o horário de silêncio (os dois ou nenhum, no formato HH:MM e com início diferente do fim).
func validarRegras(in *CanalMensagemInput) error {
	if in.SilencioInicio == nil && in.SilencioFim == nil {
		return nil
	}
	// Só um dos dois informado: o outro vem do que já existe; a conferência final acontece em aplicar (via regrasValidas).
	for _, p := range []*string{in.SilencioInicio, in.SilencioFim} {
		if p != nil && *p != "" && !reHora.MatchString(*p) {
			return apperr.InvalidMsg("Use o horário no formato HH:MM (ex.: 21:00).")
		}
	}
	return nil
}

// aplicar mescla o que veio na entrada (omitido = mantém).
func (r *regrasCanal) aplicar(in CanalMensagemInput) {
	if in.SilencioInicio != nil {
		r.inicio = *in.SilencioInicio
	}
	if in.SilencioFim != nil {
		r.fim = *in.SilencioFim
	}
	if r.inicio == "" || r.fim == "" || r.inicio == r.fim { // meio configurado ou janela vazia = sem silêncio
		r.inicio, r.fim = "", ""
	}
	if in.LimitePorDia != nil {
		r.dia = *in.LimitePorDia
	}
	if in.LimitePorContatoDia != nil {
		r.contato = *in.LimitePorContatoDia
	}
	if in.CobrancaAtiva != nil {
		r.cobranca = *in.CobrancaAtiva
	}
}

// novaInstancia gera o nome da instância da empresa na Evolution: só o servidor escolhe, e é único no sistema.
func novaInstancia() string { return "nx" + token.Hex(8) }

// emSilencio diz se o instante cai no horário de silêncio e, se cair, quando ele termina. O horário é o de Brasília e pode
// atravessar a meia-noite (21:00 às 08:00).
func (r regrasCanal) emSilencio(agora time.Time) (bool, time.Time) {
	if r.inicio == "" {
		return false, time.Time{}
	}
	n := agora.In(br.Local())
	hhmm := func(s string) int {
		t, _ := time.Parse("15:04", s)
		return t.Hour()*60 + t.Minute()
	}
	i, f, m := hhmm(r.inicio), hhmm(r.fim), n.Hour()*60+n.Minute()
	dentro := m >= i && m < f
	if i > f { // atravessa a meia-noite
		dentro = m >= i || m < f
	}
	if !dentro {
		return false, time.Time{}
	}
	fim := time.Date(n.Year(), n.Month(), n.Day(), f/60, f%60, 0, 0, br.Local())
	if !fim.After(n) {
		fim = fim.AddDate(0, 0, 1)
	}
	return true, fim
}
