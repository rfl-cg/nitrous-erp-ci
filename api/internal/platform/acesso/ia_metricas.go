package acesso

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/metricas"
)

// PERM-41 (permissoes-v2.md §28): as métricas de IA do motor de acesso. Rótulos de conjunto fechado (motivo, nível, canal); nunca pessoa,
// empresa ou nome de ferramenta.
const msgFerramentaForaDoPerfil = "ferramenta_fora_do_perfil"

var (
	iaRecusas    sync.Map // «motivo\x00canal» → *atomic.Int64
	iaTetos      sync.Map // «nivel\x00canal» → *atomic.Int64
	iaReservaH   = metricas.NovoHist(0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1)
	hookRecusaIA atomic.Pointer[func(ctx context.Context, tipo TipoIA, nome, motivo string)]
)

// RegistrarRecusaIA liga o gancho que grava a recusa de ferramenta de IA na trilha de acesso (o pacote acessolog fica acima deste).
func RegistrarRecusaIA(f func(ctx context.Context, tipo TipoIA, nome, motivo string)) {
	hookRecusaIA.Store(&f)
}

func splitNul(s string) [2]string {
	for i := 0; i < len(s); i++ {
		if s[i] == 0 {
			return [2]string{s[:i], s[i+1:]}
		}
	}
	return [2]string{s, ""}
}

func canalIA(canal string) string {
	switch canal {
	case "mcp", "ia", "telegram", "whatsapp", "voz", "app", "sistema":
		return canal
	case "":
		return "api"
	}
	return "outro"
}

func contarCaso(m *sync.Map, a, b string) {
	k := a + "\x00" + canalIA(b)
	v, ok := m.Load(k)
	if !ok {
		v, _ = m.LoadOrStore(k, new(atomic.Int64))
	}
	v.(*atomic.Int64).Add(1)
}

// MedirRecusaIA conta nitrous_ia_ferramenta_recusada_total (motivo: fora_do_perfil, canal, versao).
func MedirRecusaIA(motivo, canal string) {
	switch motivo {
	case "fora_do_perfil", "canal", "versao":
	default:
		motivo = "fora_do_perfil"
	}
	contarCaso(&iaRecusas, motivo, canal)
}

// MedirTetoIA conta nitrous_ia_teto_recusas_total (nível: empresa, origem = o sub-teto diário de uma função, grupo, pessoa, plataforma = o teto mensal do console).
func MedirTetoIA(nivel, canal string) {
	switch nivel {
	case "empresa", "origem", "grupo", "pessoa", "plataforma":
	default:
		return
	}
	contarCaso(&iaTetos, nivel, canal)
}

// MedirReservaIA registra a duração da reserva de gasto (nitrous_ia_reserva_segundos).
func MedirReservaIA(inicio time.Time) { iaReservaH.Observar(time.Since(inicio).Nanoseconds()) }

// ForaDoPerfilIA diz se o erro é a recusa de uma ferramenta que o perfil de IA não oferece.
func ForaDoPerfilIA(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Kind == apperr.KindForbidden && ae.Msg == msgFerramentaForaDoPerfil
}

// AnotarRecusaIA conta e grava a recusa de uma ferramenta de IA que o modelo (ou o MCP, por nome) tentou CHAMAR. Quem só filtra a lista de
// ferramentas oferecidas não chama: oferecer menos não é sondagem. Erro de outra natureza não faz nada.
func AnotarRecusaIA(ctx context.Context, t TipoIA, nome string, err error) {
	if !ForaDoPerfilIA(err) {
		return
	}
	MedirRecusaIA("fora_do_perfil", authctx.Atual(ctx).Canal)
	if f := hookRecusaIA.Load(); f != nil {
		(*f)(ctx, t, nome, "ia_ferramenta_fora_do_perfil")
	}
}

func init() {
	metricas.Registrar("acesso_ia", func(e *metricas.Escritor) {
		iaRecusas.Range(func(k, v any) bool {
			p := splitNul(k.(string))
			e.Contador("nitrous_ia_ferramenta_recusada_total", "Ferramentas de IA recusadas pelo perfil", float64(v.(*atomic.Int64).Load()), "motivo", p[0], "canal", p[1])
			return true
		})
		iaTetos.Range(func(k, v any) bool {
			p := splitNul(k.(string))
			e.Contador("nitrous_ia_teto_recusas_total", "Chamadas de IA recusadas por teto de gasto", float64(v.(*atomic.Int64).Load()), "nivel", p[0], "canal", p[1])
			return true
		})
		iaReservaH.Escrever(e, "nitrous_ia_reserva_segundos", "Duração da reserva de gasto de IA")
	})
}
