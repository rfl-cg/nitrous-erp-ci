package acesso

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"nitrous/api/internal/platform/metricas"
)

// PERM-31 (permissoes-v2.md §28): as métricas do motor de acesso. Contadores atômicos no caminho quente (sem trava, sem E/S) e rótulos só de
// conjunto pequeno e fechado: efeito, código do motivo, módulo (primeiro trecho da ação) e canal. Nunca pessoa, empresa ou valor.
var (
	decisoesTotal sync.Map // «efeito\x00motivo\x00modulo\x00canal» → *atomic.Int64
	decisaoHist   sync.Map // módulo → *metricas.Hist
	compilarHist  = metricas.NovoHist(0.00005, 0.0001, 0.00025, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.05)
	cacheAcertos  atomic.Int64
	cacheFaltas   atomic.Int64
	cacheVersoes  atomic.Int64
)

var limitesDecisao = []float64{0.000001, 0.0000025, 0.00001, 0.000025, 0.0001, 0.00025, 0.001, 0.005}

func contarDecisao(d Decisao, acao Acao, canal string, inicio time.Time) {
	motivo := "sem_motivo"
	if len(d.Motivos) > 0 {
		motivo = d.Motivos[0].Codigo
	}
	contar(d.Efeito, motivo, acao, canal, inicio)
}

// contarPermissao conta a decisão do caminho comum dos services (ExigirQualquer): conceder ou faltar a permissão.
func contarPermissao(permitiu bool, acao string, canal string, inicio time.Time) {
	if permitiu {
		contar(Permitir, MotivoConcedida, Acao(acao), canal, inicio)
		return
	}
	contar(Negar, MotivoAusente, Acao(acao), canal, inicio)
}

func contar(efeito Efeito, motivo string, acao Acao, canal string, inicio time.Time) {
	modulo := ModuloDe(acao)
	switch canal {
	case "":
		canal = "api"
	case "api", "mcp", "ia", "telegram", "whatsapp", "agendador", "campo", "contador":
	default:
		canal = "outro"
	}
	switch modulo {
	case "cadastros", "vendas", "financeiro", "clientes", "config", "estoque", "compras", "fiscal", "relatorios", "itens", "usuarios", "ia", "alcada", "crm", "contabilidade", "agenda", "integracoes", "configuracoes", "aprovacoes", "plataforma", "pedidos", "rotas", "painel", "canais", "equipe", "marketing", "prospeccao":
	default:
		modulo = "outro"
	}
	k := efeito.String() + "\x00" + motivo + "\x00" + modulo + "\x00" + canal
	v, ok := decisoesTotal.Load(k)
	if !ok {
		v, _ = decisoesTotal.LoadOrStore(k, new(atomic.Int64))
	}
	v.(*atomic.Int64).Add(1)
	h, ok := decisaoHist.Load(modulo)
	if !ok {
		h, _ = decisaoHist.LoadOrStore(modulo, metricas.NovoHist(limitesDecisao...))
	}
	h.(*metricas.Hist).Observar(time.Since(inicio).Nanoseconds())
}

var excessos, confirmacoes sync.Map

func MedirExcesso(chave string, faixa FaixaLimite) {
	if _, ok := InfoLimite(chave); !ok || (faixa != FaixaAprovacao && faixa != FaixaNegado) {
		return
	}
	v, _ := excessos.LoadOrStore([2]string{chave, string(faixa)}, new(atomic.Int64))
	v.(*atomic.Int64).Add(1)
}
func MedirConfirmacao(metodo string, err error) {
	if !MetodoValido(metodo) {
		return
	}
	resultado := "sucesso"
	if err != nil {
		resultado = "recusa"
	}
	v, _ := confirmacoes.LoadOrStore([2]string{metodo, resultado}, new(atomic.Int64))
	v.(*atomic.Int64).Add(1)
}

func init() {
	metricas.Registrar("acesso", func(e *metricas.Escritor) {
		excessos.Range(func(k, v any) bool {
			a := k.([2]string)
			e.Contador("nitrous_limite_excedido_total", "Limites excedidos", float64(v.(*atomic.Int64).Load()), "chave", a[0], "faixa", a[1])
			return true
		})
		confirmacoes.Range(func(k, v any) bool {
			a := k.([2]string)
			e.Contador("nitrous_confirmacao_total", "Provas de identidade", float64(v.(*atomic.Int64).Load()), "metodo", a[0], "resultado", a[1])
			return true
		})
		decisoesTotal.Range(func(k, v any) bool {
			p := strings.Split(k.(string), "\x00")
			e.Contador("nitrous_acesso_decisoes_total", "Decisões do motor de acesso nos services", float64(v.(*atomic.Int64).Load()), "efeito", p[0], "motivo", p[1], "modulo", p[2], "canal", p[3])
			return true
		})
		decisaoHist.Range(func(k, v any) bool {
			v.(*metricas.Hist).Escrever(e, "nitrous_acesso_decisao_segundos", "Duração de uma decisão do motor de acesso", "modulo", k.(string))
			return true
		})
		compilarHist.Escrever(e, "nitrous_acesso_compilar_segundos", "Duração da compilação da política de uma pessoa")
		e.Contador("nitrous_acesso_cache_total", "Consultas ao cache da política compilada", float64(cacheAcertos.Load()), "resultado", "acerto")
		e.Contador("nitrous_acesso_cache_total", "Consultas ao cache da política compilada", float64(cacheFaltas.Load()), "resultado", "falta")
		e.Contador("nitrous_acesso_cache_total", "Consultas ao cache da política compilada", float64(cacheVersoes.Load()), "resultado", "versao")
		for par, n := range DivergenciasSombraTotal() {
			e.Contador("nitrous_acesso_sombra_divergencias_total", "Divergências entre o modo compatível e a política nova", float64(n), "modulo", par[0], "motivo", par[1])
		}
	})
}
