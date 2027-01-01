package acesso

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
)

// Modo é como o motor responde numa empresa e módulo (permissoes-v2.md §25.3).
type Modo string

const (
	// ModoCompat (padrão): o motor responde pelas regras traduzidas; nenhuma tabela nova é lida para decidir.
	ModoCompat Modo = "compat"
	// ModoSombra: calcula a decisão com a configuração nova da empresa, compara com a compat, APLICA a compat e grava a divergência.
	ModoSombra Modo = "sombra"
	// ModoAtivo: aplica a configuração nova. Ainda não há configuração nova para aplicar (PERM-05 em diante), então hoje responde como compat.
	ModoAtivo Modo = "ativo"
)

// Valido diz se é um dos três modos do spec.
func (m Modo) Valido() bool { return m == ModoCompat || m == ModoSombra || m == ModoAtivo }

// Motivos de uma divergência (códigos estáveis: viram rótulo de métrica e texto da tela).
const (
	MotivoSombraMaisRestrita   = "sombra.mais_restrita"   // a compat permite e a configuração nova negaria
	MotivoSombraMaisPermissiva = "sombra.mais_permissiva" // a compat nega e a configuração nova permitiria
)

// Janela da amostragem: no máximo uma linha por (empresa, sujeito, ação, motivo) por janela; a métrica conta todas.
const janelaAmostra = time.Minute

// RetencaoSombraDias é a retenção de acesso_divergencias (a rotina «acesso-divergencias» do registro único de retenção, platform/retencao).
const RetencaoSombraDias = 30

// LerModos lê acesso_config.modo ({"vendas":"sombra","*":"compat"}). Valor desconhecido é ignorado (vale compat). O compat explícito de um
// módulo é guardado enquanto houver algum módulo fora do compat, porque ele vence o coringa «*» («*»: sombra, «vendas»: compat). Sem nenhum
// módulo fora do compat devolve nil, que é o caminho barato do motor; JSON inválido também vira nil: nunca derruba a autenticação.
func LerModos(raw []byte) map[string]string {
	if len(raw) <= 2 { // «{}»: a empresa que nunca mexeu (o caso comum, sem custo de JSON)
		return nil
	}
	var m map[string]string
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	out := map[string]string{}
	fora := false
	for k, v := range m {
		if mo := Modo(v); mo.Valido() {
			out[k] = v
			fora = fora || mo != ModoCompat
		}
	}
	if !fora {
		return nil
	}
	return out
}

func modosDe(m map[string]string) map[string]Modo {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]Modo, len(m))
	fora := false
	for k, v := range m {
		if mo := Modo(v); mo.Valido() {
			out[k] = mo
			fora = fora || mo != ModoCompat
		}
	}
	if !fora {
		return nil
	}
	return out
}

func impressaoModos(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	ks := make([]string, 0, len(m))
	for k, v := range m {
		ks = append(ks, k+"="+v)
	}
	sort.Strings(ks)
	return strings.Join(ks, ";")
}

// ModuloDe é o módulo (chave de acesso_config.modo) de uma ação: o primeiro trecho da chave, com «cadastros» valendo «clientes».
// Os módulos do spec (vendas, clientes, financeiro, estoque, fiscal, config, ia) valem pelo nome; qualquer outro vale pelo próprio
// primeiro trecho e só é alcançado pelo coringa «*».
func ModuloDe(a Acao) string {
	s := string(a)
	if i := strings.IndexByte(s, '.'); i >= 0 {
		s = s[:i]
	}
	if s == "cadastros" {
		return "clientes"
	}
	return s
}

// modoDe devolve o modo do módulo na empresa: o do módulo, senão o do «*», senão compat.
func (c *Compilada) modoDe(modulo string) Modo {
	if m, ok := c.modos[modulo]; ok {
		return m
	}
	if m, ok := c.modos["*"]; ok {
		return m
	}
	return ModoCompat
}

// Modos devolve os módulos fora do compat desta política compilada (testes e a tela).
func (c *Compilada) Modos() map[string]Modo { return c.modos }

// ---- Chave geral e decisor novo ----

var forcarCompat atomic.Bool

// ForcarCompat (NITROUS_ACESSO_FORCAR_COMPAT=true) faz o motor ignorar acesso_config em toda a instância: só operação (§25.6).
// Vale na hora, para quem já está autenticado também.
func ForcarCompat(v bool) {
	forcarCompat.Store(v)
	if v {
		slog.Warn("acesso: NITROUS_ACESSO_FORCAR_COMPAT ligado: o motor ignora acesso_config e responde só pelas regras de hoje (compat)")
	}
}

// DecisorNovo calcula o efeito com a configuração nova da empresa. O padrão é decisorCamadas (grupos e ajustes, PERM-22); um decisor
// registrado o substitui (as tarefas seguintes e os testes). Sem configuração nova na pessoa, o novo é igual à compat e nunca há divergência.
type DecisorNovo func(p authctx.Principal, q Pergunta) Efeito

var decisorNovo atomic.Pointer[DecisorNovo]

// RegistrarDecisorNovo instala o decisor da configuração nova; nil o remove.
func RegistrarDecisorNovo(f DecisorNovo) {
	if f == nil {
		decisorNovo.Store(nil)
		return
	}
	decisorNovo.Store(&f)
}

// sombrear roda a comparação do modo sombra. Custo na empresa que nunca mexeu: um teste de nil.
func (c *Compilada) sombrear(p authctx.Principal, acao Acao, compat bool) {
	if c.modos == nil || forcarCompat.Load() {
		return
	}
	modulo := ModuloDe(acao)
	if c.modoDe(modulo) != ModoSombra {
		return
	}
	decisor := DecisorNovo(decisorCamadas) // o das camadas de grupo e ajuste (PERM-22), salvo outro registrado (testes)
	if f := decisorNovo.Load(); f != nil {
		decisor = *f
	}
	novo := decisor(p, Pergunta{Acao: acao}) != Negar
	if novo == compat {
		return
	}
	motivo := MotivoSombraMaisRestrita
	if novo {
		motivo = MotivoSombraMaisPermissiva
	}
	registrarDivergencia(p, modulo, acao, compat, novo, motivo)
}

// ---- Métricas (nitrous_acesso_sombra_divergencias_total{modulo,motivo}) ----

var divergenciasTotal sync.Map // «modulo\x00motivo» → *atomic.Int64

// DivergenciasSombraTotal é o contador nitrous_acesso_sombra_divergencias_total: divergências vistas desde a subida, por módulo e motivo
// (sem empresa nem pessoa como rótulo). O exportador de métricas (O-0x) lê daqui.
func DivergenciasSombraTotal() map[[2]string]int64 {
	out := map[[2]string]int64{}
	divergenciasTotal.Range(func(k, v any) bool {
		par := strings.SplitN(k.(string), "\x00", 2)
		out[[2]string{par[0], par[1]}] = v.(*atomic.Int64).Load()
		return true
	})
	return out
}

func contarDivergencia(modulo, motivo string) {
	v, _ := divergenciasTotal.LoadOrStore(modulo+"\x00"+motivo, new(atomic.Int64))
	v.(*atomic.Int64).Add(1)
}

// ---- Gravação amostrada em acesso_divergencias ----

// Divergencia é uma linha de acesso_divergencias.
type Divergencia struct {
	ID           uuid.UUID
	TenantID     uuid.UUID
	Modulo       string
	Acao         Acao
	SujeitoTipo  string
	SujeitoID    uuid.UUID
	EfeitoCompat string // «permitir» ou «negar»
	EfeitoNovo   string
	Motivo       string
	Em           time.Time
}

const tamanhoFila = 1024

var sombra = struct {
	mu      sync.Mutex
	banco   *db.DB
	fila    []Divergencia
	amostra map[string]time.Time
	descart atomic.Int64
}{amostra: map[string]time.Time{}}

func sujeitoDe(p authctx.Principal) (string, uuid.UUID) {
	switch p.Tipo {
	case "chave_api":
		return p.Tipo, p.APIKeyID
	case "contador":
		return p.Tipo, p.ContadorID
	}
	return p.Tipo, p.UserID
}

// registrarDivergencia conta a divergência e, se o banco estiver ligado e a amostra permitir, a põe na fila de gravação. Nunca bloqueia
// nem falha: a decisão que o usuário vê é sempre a compat.
func registrarDivergencia(p authctx.Principal, modulo string, acao Acao, compat, novo bool, motivo string) {
	contarDivergencia(modulo, motivo)
	tipo, sujeito := sujeitoDe(p)
	agora := time.Now()
	chave := p.TenantID.String() + "|" + sujeito.String() + "|" + string(acao) + "|" + motivo
	sombra.mu.Lock()
	defer sombra.mu.Unlock()
	if sombra.banco == nil {
		return
	}
	if ultima, ok := sombra.amostra[chave]; ok && agora.Sub(ultima) < janelaAmostra {
		return
	}
	if len(sombra.amostra) > 20000 { // poda: a janela é curta, o que passou dela não faz falta
		for k, v := range sombra.amostra {
			if agora.Sub(v) >= janelaAmostra {
				delete(sombra.amostra, k)
			}
		}
	}
	if len(sombra.fila) >= tamanhoFila {
		sombra.descart.Add(1)
		return
	}
	sombra.amostra[chave] = agora
	sombra.fila = append(sombra.fila, Divergencia{ID: uuid.Must(uuid.NewV7()), TenantID: p.TenantID, Modulo: modulo, Acao: acao, SujeitoTipo: tipo, SujeitoID: sujeito,
		EfeitoCompat: efeitoTexto(compat), EfeitoNovo: efeitoTexto(novo), Motivo: motivo, Em: agora})
}

func efeitoTexto(permitir bool) string {
	if permitir {
		return "permitir"
	}
	return "negar"
}

// UsarBancoSombra liga a gravação de divergências neste banco (nil desliga e esvazia a fila). IniciarSombra chama; os testes usam direto
// com DescarregarSombra.
func UsarBancoSombra(d *db.DB) {
	sombra.mu.Lock()
	defer sombra.mu.Unlock()
	sombra.banco = d
	sombra.fila = nil
	sombra.amostra = map[string]time.Time{}
}

// DescartesSombra conta as divergências que não couberam na fila (análogo ao nitrous_acesso_log_descartes_total).
func DescartesSombra() int64 { return sombra.descart.Load() }

// DescarregarSombra grava a fila em acesso_divergencias, uma transação por empresa (RLS), e devolve quantas linhas gravou. Falha de
// uma empresa não perde as outras: o erro devolvido é o primeiro; as linhas que falharam são descartadas (é amostra).
func DescarregarSombra(ctx context.Context) (int, error) {
	sombra.mu.Lock()
	d, fila := sombra.banco, sombra.fila
	sombra.fila = nil
	sombra.mu.Unlock()
	if d == nil || len(fila) == 0 {
		return 0, nil
	}
	porEmpresa := map[uuid.UUID][]Divergencia{}
	for _, v := range fila {
		porEmpresa[v.TenantID] = append(porEmpresa[v.TenantID], v)
	}
	gravadas := 0
	var primeiro error
	for tenant, linhas := range porEmpresa {
		tctx := authctx.With(ctx, authctx.Principal{TenantID: tenant, Tipo: "usuario", Nome: "Modo sombra"})
		err := d.Tx(tctx, func(tx pgx.Tx) error {
			for _, v := range linhas {
				if _, err := tx.Exec(tctx, `INSERT INTO acesso_divergencias (id, tenant_id, modulo, acao, sujeito_tipo, sujeito_id, efeito_compat, efeito_novo, motivo, criado_em)
					VALUES ($1, app_tenant(), $2, $3, $4, NULLIF($5, $6::uuid), $7, $8, $9, $10)`,
					v.ID, v.Modulo, string(v.Acao), v.SujeitoTipo, v.SujeitoID, uuid.Nil, v.EfeitoCompat, v.EfeitoNovo, v.Motivo, v.Em); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			slog.WarnContext(ctx, "acesso: falha ao gravar divergências do modo sombra", "linhas", len(linhas), "err", err)
			if primeiro == nil {
				primeiro = err
			}
			continue
		}
		gravadas += len(linhas)
	}
	return gravadas, primeiro
}

// intervaloSombra é o intervalo entre gravações da fila.
const intervaloSombra = 5 * time.Second

// IniciarSombra liga a gravação de divergências neste banco e a descarrega a cada poucos segundos até o contexto acabar. O canal fecha
// quando o laço termina (grupo de desligamento, ROB-26). O que ficou na fila ao desligar é amostra e se perde.
func IniciarSombra(ctx context.Context, d *db.DB) <-chan struct{} {
	UsarBancoSombra(d)
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "acesso: gravação do modo sombra", AtrasoInicial: intervaloSombra, Intervalo: intervaloSombra, ErroJaRegistrado: true},
		func(ctx context.Context) error {
			_, err := DescarregarSombra(ctx)
			return err
		})
}

// DivergenciasRecentes conta as linhas de acesso_divergencias dos últimos dias na empresa do tx («nos últimos 7 dias, 14 ações teriam mudado»).
func DivergenciasRecentes(ctx context.Context, tx pgx.Tx, dias int) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM acesso_divergencias WHERE criado_em >= now() - make_interval(days => $1)`, dias).Scan(&n)
	return n, err
}
