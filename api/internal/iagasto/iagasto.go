// Package iagasto é o razão do gasto com IA por empresa (IA-00): um teto diário em micro-dólares, compartilhado entre o Assistente,
// a voz, o resumo diário e o monitor de preços (LX-09). Toda chamada paga a um provedor de IA reserva o pior caso ANTES (numa
// transação com trava por empresa e dia, então duas chamadas ao mesmo tempo nunca passam do teto juntas) e acerta o custo real
// DEPOIS. O dia é o de São Paulo; o resumo diário tem uma reserva própria que as outras origens não podem consumir.
//
// Quem chama um provedor de IA por qualquer motivo usa Reservar/Liquidar/Cancelar (ou o provedor embrulhado de assistente.ProvedorComTeto):
// nenhuma outra tabela de gasto deve existir. O teto do LX-09 (monitor_config.teto_diario_microusd) migra para cá quando o LX-09 entrar.
package iagasto

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

const (
	OrigemAssistente = "assistente"
	OrigemVoz        = "voz"
	OrigemResumo     = "resumo"
	OrigemMonitor    = "monitor"
	OrigemFachada    = "fachada" // leitura da foto da fachada na Prospecção (LX-06b)
	// OrigemLerPedido (CRM-G07): a leitura de foto ou PDF de um pedido (a transcrição do áudio segue na origem «voz»). Divide o teto diário.
	OrigemLerPedido = "ler_pedido"
	// OrigemAtendimento (CH-IA): as respostas automáticas aos clientes no WhatsApp. Divide o mesmo teto diário da empresa.
	OrigemAtendimento = "atendimento"
	// OrigemPermissoes (CD-41): a sugestão de permissões por cargo.
	OrigemPermissoes = "permissoes"

	TetoPadraoMicroUSD    int64 = 1_000_000 // US$ 1,00 por dia
	ReservaResumoPadrao   int64 = 50_000    // US$ 0,05 só do resumo diário
	validadeReserva             = 10 * time.Minute
	CodigoTeto                  = "teto_ia"
	CodigoTetoOrigem            = "teto_ia_origem" // o sub-teto da origem (ex.: respostas automáticas) acabou, mesmo com o teto geral livre
	CodigoDesligada             = "ia_desligada"
	CodigoTetoPlataforma        = "teto_ia_plataforma" // o teto mensal de todas as empresas, definido no console (CD-41)
	fusoDia                     = "America/Sao_Paulo"
	precoReservaFallbackE int64 = 1_320_000 // modelo sem preço cadastrado: o mais caro conhecido, para nunca subestimar
	precoReservaFallbackC int64 = 26_400
	precoReservaFallbackS int64 = 3_960_000
)

// ForaDaCota são as origens que a configuração de IA da empresa não alcança: o monitor de preços tem chave e teto próprios
// (monitor_config) e a sugestão de permissões por cargo nunca teve teto. Passam pelo razão para a parada, o teto do sistema e o teto
// mensal do console valerem também para elas, e não consomem o teto da empresa.
var ForaDaCota = []string{OrigemMonitor, OrigemPermissoes}

// MsgFuncaoDesligada é a recusa quando o desligamento vem do console do dono, não da empresa.
const MsgFuncaoDesligada = "Esta função de IA está temporariamente desativada."

const msgEmpresaDesligada = "A IA está desativada nas configurações da empresa."

const msgTetoPlataforma = "O limite de uso de IA do sistema foi atingido neste mês."

func msgTetoSistema(gasto, teto int64) string {
	return fmt.Sprintf("O limite diário de IA definido pelo sistema para esta empresa foi atingido (US$ %s de US$ %s). Ele é renovado à meia-noite.", FormatarUSD(gasto), FormatarUSD(teto))
}

// Recusa reconhece o «a IA não pode responder agora» (desligada, teto do dia ou teto mensal do sistema) e devolve o código e o texto,
// que é verdadeiro para a causa (empresa ou console). Quem mostra a recusa usa este texto, sem escrever outro.
func Recusa(err error) (codigo, msg string, ok bool) {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		return "", "", false
	}
	switch ae.Code {
	case CodigoDesligada, CodigoTeto, CodigoTetoPlataforma:
		return ae.Code, ae.Msg, true
	}
	return "", "", false
}

type Ledger struct{ db *db.DB }

// relogio é o «agora» do razão para decidir o dia (São Paulo) e o mês de uma reserva; só os testes o trocam (FixarRelogio).
var relogio = time.Now

// FixarRelogio troca o relógio do razão e devolve a função que o restaura (uso exclusivo de teste: virada de dia e de mês).
func FixarRelogio(f func() time.Time) (restaurar func()) {
	ant := relogio
	relogio = f
	return func() { relogio = ant }
}

func New(d *db.DB) *Ledger { return &Ledger{db: d} }

// Config é a regra de gasto da empresa.
type Config struct {
	Ligada                bool
	TetoMicroUSD          int64
	ReservaResumoMicroUSD int64
	WhatsAppLigado        bool   // WA-02: a equipe pode conversar com o Assistente pelo WhatsApp (desligado por padrão)
	Esforco               string // IA-ESFORCO-62: nível de raciocínio do chat do Assistente («padrao» = o de sempre)
}

// Uso é o que a tela mostra: «IA hoje: US$ x de 1,00».
type Uso struct {
	Dia           string    `json:"dia"`
	Ligada        bool      `json:"ligada"`
	GastoMicroUSD int64     `json:"gasto_microusd"`
	TetoMicroUSD  int64     `json:"teto_microusd"`
	RestaMicroUSD int64     `json:"resta_microusd"`
	ZeraEm        time.Time `json:"zera_em"`
	// Tokens de entrada das chamadas de hoje e a parte deles lida do cache de prompt (IA-V2-02).
	EntradaTokens int64  `json:"entrada_tokens"`
	CacheTokens   int64  `json:"cache_tokens"`
	AvisoSistema  string `json:"aviso_sistema,omitempty" doc:"Preenchido quando quem impede o Assistente de responder é um controle do console do sistema"`
	Esforco       string `json:"-"` // o nível escolhido pela empresa (IA-ESFORCO-62)
}

// Pedido descreve o que a chamada vai gastar no pior caso.
type Pedido struct {
	Origem        string
	Canal         string // opcional: canal explícito do servidor (app, voz, whatsapp); vazio usa a origem ou o canal do contexto
	Modelo        string
	EntradaTokens int // estimativa (a entrada é medida por aproximação do tamanho do texto)
	SaidaMaxima   int // o limite de tokens de saída pedido ao provedor
	EscritaCache  int // parte da entrada que pode ser gravada no cache de prompt (custa mais que a entrada comum)
	SegundosAudio int
	// TetoOrigem (opcional): sub-teto diário desta origem, conferido DENTRO da mesma trava da reserva (duas chamadas ao mesmo tempo não passam juntas).
	TetoOrigem int64
	CustoFixo  int64 // quando o custo não vem de tokens (ex.: transcrição por minuto), o valor em micro-dólares
}

// Reserva identifica o valor separado para uma chamada em andamento.
type Reserva struct {
	ID            uuid.UUID
	Dia           string
	EstimadoMicro int64
}

// Consumo é o que o provedor devolveu.
type Consumo struct {
	Provedor, Modelo string
	Entrada, Cache   int // Entrada inclui os tokens de cache; Cache é a parte que veio do cache
	Escrita          int // parte da entrada gravada no cache (só a Anthropic); o razão a guarda dentro de Entrada e cobra a sobretaxa no custo
	Saida            int
	SegundosAudio    int
	CustoFixo        int64
}

func carregarConfig(ctx context.Context, tx pgx.Tx) (Config, error) {
	c := Config{Ligada: true, TetoMicroUSD: TetoPadraoMicroUSD, ReservaResumoMicroUSD: ReservaResumoPadrao, Esforco: "padrao"}
	err := tx.QueryRow(ctx, `SELECT ia_ligada, teto_diario_microusd, reserva_resumo_microusd, whatsapp_ligado, esforco FROM ia_config`).Scan(&c.Ligada, &c.TetoMicroUSD, &c.ReservaResumoMicroUSD, &c.WhatsAppLigado, &c.Esforco)
	if err != nil && err != pgx.ErrNoRows {
		return c, err
	}
	return c, nil
}

// LerConfig devolve a regra da empresa (o padrão onde ela ainda não mexeu).
func (l *Ledger) LerConfig(ctx context.Context) (Config, error) {
	var c Config
	err := l.db.Tx(ctx, func(tx pgx.Tx) (e error) { c, e = carregarConfig(ctx, tx); return })
	return c, err
}

// SalvarConfig grava o teto e o liga/desliga (a permissão é conferida por quem chama).
func (l *Ledger) SalvarConfig(ctx context.Context, c Config) error {
	return l.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO ia_config (tenant_id, ia_ligada, teto_diario_microusd, reserva_resumo_microusd, whatsapp_ligado, esforco) VALUES (app_tenant(), $1, $2, $3, $4, COALESCE(NULLIF($5, ''), 'padrao'))
			ON CONFLICT (tenant_id) DO UPDATE SET ia_ligada = EXCLUDED.ia_ligada, teto_diario_microusd = EXCLUDED.teto_diario_microusd,
			reserva_resumo_microusd = EXCLUDED.reserva_resumo_microusd, whatsapp_ligado = EXCLUDED.whatsapp_ligado, esforco = EXCLUDED.esforco, atualizado_em = now()`, c.Ligada, c.TetoMicroUSD, c.ReservaResumoMicroUSD, c.WhatsAppLigado, c.Esforco)
		return err
	})
}

const sqlDia = `(now() AT TIME ZONE '` + fusoDia + `')::date`

type precos struct{ entrada, cache, saida int64 }

// precosPadrao são os preços da Anthropic (IA-V2-11), em micro-dólares por 1 milhão de tokens, que a tabela ia_precos não traz
// (a DeepSeek entrou pela migration 0248; este pedido não cria migration). A linha da tabela, se existir, vale mais.
var precosPadrao = map[string]precos{
	"claude-sonnet-5-5": {entrada: 2_000_000, cache: 100_000, saida: 10_000_000},
	"claude-haiku-5-5":  {entrada: 100_000, cache: 10_000, saida: 500_000},
}

// precoPadrao acha o preço do modelo no código: nome exato ou o mesmo nome com sufixo de data (claude-sonnet-5-5-20261201).
func precoPadrao(modelo string) (precos, bool) {
	if p, ok := precosPadrao[modelo]; ok {
		return p, true
	}
	for nome, p := range precosPadrao {
		if strings.HasPrefix(modelo, nome+"-") {
			return p, true
		}
	}
	return precos{}, false
}

func carregarPrecos(ctx context.Context, tx pgx.Tx, modelo string) precos {
	var p precos
	if err := tx.QueryRow(ctx, `SELECT entrada_microusd_mtok, cache_microusd_mtok, saida_microusd_mtok FROM ia_precos WHERE modelo = $1`, modelo).Scan(&p.entrada, &p.cache, &p.saida); err == nil {
		return p
	}
	if p, ok := precoPadrao(modelo); ok {
		return p
	}
	return precos{precoReservaFallbackE, precoReservaFallbackC, precoReservaFallbackS}
}

// custo em micro-dólares, arredondado para cima (nunca subestima). `cache` (lido) e `escrita` (gravado) são partes de `entrada`;
// gravar no cache de 5 minutos custa 1,25 vez a entrada (Anthropic). Sem escrita, a conta é a de sempre.
func (p precos) custo(entrada, cache, escrita, saida int) int64 {
	cache = min(cache, entrada)
	escrita = min(escrita, entrada-cache)
	quartos := 4*(int64(entrada-cache-escrita)*p.entrada+int64(cache)*p.cache+int64(saida)*p.saida) + 5*int64(escrita)*p.entrada
	return (quartos + 3_999_999) / 4_000_000
}

// plataforma são os tetos e desligamentos do dono do produto (CD-41, plataforma_ia_limites) que valem para a empresa da transação.
// Sem linha gravada, tudo vazio: nada limitado nem desligado.
type plataforma struct {
	paradaTotal    bool
	funcoesParadas []string
	tetoDiario     *int64 // teto diário do sistema para esta empresa
	tetoMensal     *int64 // teto do mês para todas as empresas
	gastoMes       *int64 // só vem quando há teto mensal
}

const sqlPlataforma = `p.parada_total, p.funcoes_paradas, p.teto_diario_microusd, p.teto_mensal_microusd, p.gasto_mes_microusd`

func (p *plataforma) destinos() []any {
	return []any{&p.paradaTotal, &p.funcoesParadas, &p.tetoDiario, &p.tetoMensal, &p.gastoMes}
}

// efetivo é o menor entre o teto da empresa e o do sistema; doSistema diz que o do sistema é o que manda.
func (p plataforma) efetivo(empresa int64) (teto int64, doSistema bool) {
	if p.tetoDiario != nil && *p.tetoDiario < empresa {
		return *p.tetoDiario, true
	}
	return empresa, false
}

// Reservar separa o pior caso da chamada. Se não couber no teto de hoje, devolve 409 («teto_ia») e a chamada NÃO deve ser feita.
// moduloDaOrigem liga a origem do gasto ao módulo de IA do perfil (origem sem módulo = núcleo: só o canal e os tetos valem).
var moduloDaOrigem = map[string]acesso.ModuloIA{OrigemFachada: acesso.IACRM, OrigemLerPedido: acesso.IAVendas}

func (l *Ledger) Reservar(ctx context.Context, pd Pedido) (Reserva, error) {
	p, ok := authctx.From(ctx)
	if !ok {
		return Reserva{}, apperr.Unauthorized("Sessão não encontrada.")
	}
	inicio := time.Now()
	defer acesso.MedirReservaIA(inicio) // PERM-41 (§28): nitrous_ia_reserva_segundos
	var r Reserva
	err := l.db.Tx(ctx, func(tx pgx.Tx) error {
		cfg, err := carregarConfig(ctx, tx)
		if err != nil {
			return err
		}
		daCota := !slices.Contains(ForaDaCota, pd.Origem)
		if daCota && !cfg.Ligada {
			return apperr.ConflictCode(CodigoDesligada, msgEmpresaDesligada)
		}
		var dia string
		var pl plataforma
		// o dia e os limites do sistema numa consulta só: sem limite gravado, a reserva custa o mesmo de antes
		const sqlDiaELimites = `SELECT d.dia::text, ` + sqlPlataforma + ` FROM (SELECT ($1::timestamptz AT TIME ZONE '` + fusoDia + `')::date AS dia) d, LATERAL app_ia_plataforma(d.dia) p`
		if err := tx.QueryRow(ctx, sqlDiaELimites, relogio()).Scan(append([]any{&dia}, pl.destinos()...)...); err != nil {
			return err
		}
		if pl.paradaTotal || slices.Contains(pl.funcoesParadas, pd.Origem) {
			return apperr.ConflictCode(CodigoDesligada, MsgFuncaoDesligada)
		}
		// Uma chamada por vez por empresa e dia: a soma e a reserva não correm em paralelo.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ia_gasto:' || app_tenant()::text || ':' || $1::text, 0))`, dia); err != nil {
			return err
		}
		est := pd.CustoFixo
		if est == 0 {
			pr := carregarPrecos(ctx, tx, pd.Modelo)
			est = pr.custo(pd.EntradaTokens, 0, pd.EscritaCache, pd.SaidaMaxima)
		}
		soma, daEmpresa, err := gastoDaEmpresaHoje(ctx, tx, dia)
		if err != nil {
			return err
		}
		reserva := int64(0)
		if pd.Origem != OrigemResumo {
			reserva = cfg.ReservaResumoMicroUSD // a reserva do resumo diário não é das outras origens
		}
		// o teto do sistema olha todo o gasto da empresa; o da empresa, só o que sempre contou nele
		if pl.tetoDiario != nil && soma+est > *pl.tetoDiario-reserva {
			return apperr.ConflictCode(CodigoTeto, msgTetoSistema(soma, *pl.tetoDiario))
		}
		if daCota && daEmpresa+est > cfg.TetoMicroUSD-reserva {
			return apperr.ConflictCode(CodigoTeto, fmt.Sprintf("O teto de IA de hoje foi atingido (US$ %s de US$ %s). Ele é renovado à meia-noite; o administrador pode aumentar o teto em Configurações.", FormatarUSD(daEmpresa), FormatarUSD(cfg.TetoMicroUSD)))
		}
		if pd.TetoOrigem > 0 {
			origem, _, err := gasto(ctx, tx, dimOrigem, pd.Origem, dia)
			if err != nil {
				return err
			}
			if origem+est > pd.TetoOrigem {
				return apperr.ConflictCode(CodigoTetoOrigem, "O teto diário desta função de IA foi atingido. Ele é renovado à meia-noite.")
			}
		}
		if pl.tetoMensal != nil {
			// Teto de todas as empresas: uma reserva por vez no sistema inteiro. A soma é relida DEPOIS da trava (instrução nova, foto
			// nova), senão duas empresas no limite passariam juntas. Ordem das travas sempre empresa → sistema.
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ia_gasto:plataforma', 0))`); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT `+sqlPlataforma+` FROM app_ia_plataforma($1::date) p`, dia).Scan(pl.destinos()...); err != nil {
				return err
			}
			if pl.tetoMensal != nil && *pl.gastoMes+est > *pl.tetoMensal {
				return apperr.ConflictCode(CodigoTetoPlataforma, msgTetoPlataforma)
			}
		}
		id := uuid.Must(uuid.NewV7())
		var uid any
		grupos := []uuid.UUID{}
		canal := pd.Canal
		if canal == "" {
			switch pd.Origem {
			case OrigemAtendimento:
				canal = acesso.CanalIAWhatsApp
			case OrigemVoz:
				canal = acesso.CanalIAVoz
			case OrigemMonitor, OrigemResumo, OrigemPermissoes:
				canal = "sistema"
			default:
				canal = acesso.CanalIADe(ctx)
			}
		}
		if p.DonoID() != uuid.Nil && canal != "sistema" {
			uid = p.DonoID()
			if f := acesso.PerfilIADe(ctx); f != nil {
				if err := acesso.ExigirCanalIA(ctx, canal); err != nil {
					return err
				}
				// uma guarda só para toda entrada de IA que passa pelo razão: a origem diz de que módulo é a função
				if m, ok := moduloDaOrigem[pd.Origem]; ok {
					if err := acesso.ExigirModuloIA(ctx, m); err != nil {
						return err
					}
				}
				var err error
				_, grupos, err = usoPerfil(ctx, tx, dia, p, est)
				if err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ia_gastos (id, tenant_id, dia, usuario_id, origem, modelo, custo_microusd,canal,grupos) VALUES ($1, app_tenant(), $2::date, $3, $4, $5, $6,$7,$8)`,
			id, dia, uid, pd.Origem, pd.Modelo, est, canal, grupos); err != nil {
			return err
		}
		r = Reserva{ID: id, Dia: dia, EstimadoMicro: est}
		return nil
	})
	medirTeto(err, p.Canal)
	return r, err
}

// medirTeto conta nitrous_ia_teto_recusas_total: o nível do teto que recusou (empresa, origem, grupo ou pessoa).
func medirTeto(err error, canal string) {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		return
	}
	switch ae.Code {
	case CodigoTeto:
		acesso.MedirTetoIA("empresa", canal)
	case CodigoTetoOrigem:
		acesso.MedirTetoIA("origem", canal)
	case CodigoTetoPlataforma:
		acesso.MedirTetoIA("plataforma", canal)
	case "teto_ia_grupo":
		acesso.MedirTetoIA("grupo", canal)
	case "teto_ia_pessoa":
		acesso.MedirTetoIA("pessoa", canal)
	}
}

// Liquidar troca a estimativa pelo custo real (o que o provedor informou). Não falha a chamada de quem já gastou: o erro só é devolvido.
func (l *Ledger) Liquidar(ctx context.Context, r Reserva, c Consumo) error {
	return l.db.Tx(ctx, func(tx pgx.Tx) error {
		custo := c.CustoFixo
		if custo == 0 {
			custo = carregarPrecos(ctx, tx, c.Modelo).custo(c.Entrada, c.Cache, c.Escrita, c.Saida)
		}
		_, err := tx.Exec(ctx, `UPDATE ia_gastos SET estado = 'liquidado', liquidado_em = now(), provedor = $2, modelo = $3, tokens_entrada = $4, tokens_cache = $5,
			tokens_saida = $6, segundos_audio = $7, custo_microusd = $8 WHERE id = $1`, r.ID, c.Provedor, c.Modelo, c.Entrada, c.Cache, c.Saida, c.SegundosAudio, custo)
		return err
	})
}

// Cancelar devolve a reserva de uma chamada que não chegou ao provedor (erro de rede, por exemplo).
func (l *Ledger) Cancelar(ctx context.Context, r Reserva) error {
	return l.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM ia_gastos WHERE id = $1 AND estado = 'reservado'`, r.ID)
		return err
	})
}

// Uso é o gasto de hoje, o teto e a hora em que volta (meia-noite de São Paulo).
func (l *Ledger) Uso(ctx context.Context) (Uso, error) {
	var u Uso
	err := l.db.Tx(ctx, func(tx pgx.Tx) error {
		cfg, err := carregarConfig(ctx, tx)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT `+sqlDia+`::text, (((`+sqlDia+` + 1)::timestamp) AT TIME ZONE '`+fusoDia+`')`).Scan(&u.Dia, &u.ZeraEm); err != nil {
			return err
		}
		total, soma, err := gastoDaEmpresaHoje(ctx, tx, u.Dia)
		if err != nil {
			return err
		}
		var pl plataforma
		if err := tx.QueryRow(ctx, `SELECT `+sqlPlataforma+` FROM app_ia_plataforma($1::date) p`, u.Dia).Scan(pl.destinos()...); err != nil {
			return err
		}
		teto, doSistema := pl.efetivo(cfg.TetoMicroUSD) // a tela da empresa mostra o teto que de fato vale hoje
		if doSistema {
			soma = total
		}
		u.Ligada, u.GastoMicroUSD, u.TetoMicroUSD = cfg.Ligada, soma, teto
		u.RestaMicroUSD = max(0, teto-soma)
		u.Esforco = cfg.Esforco
		switch {
		case pl.paradaTotal || slices.Contains(pl.funcoesParadas, OrigemAssistente):
			u.AvisoSistema = MsgFuncaoDesligada
		case pl.tetoMensal != nil && *pl.gastoMes >= *pl.tetoMensal:
			u.AvisoSistema = msgTetoPlataforma
		case pl.tetoDiario != nil && total >= *pl.tetoDiario:
			u.AvisoSistema = msgTetoSistema(total, *pl.tetoDiario)
		}
		return tx.QueryRow(ctx, `SELECT COALESCE(sum(tokens_entrada), 0)::bigint, COALESCE(sum(tokens_cache), 0)::bigint FROM ia_gastos
			WHERE dia = $1::date AND estado = 'liquidado'`, u.Dia).Scan(&u.EntradaTokens, &u.CacheTokens)
	})
	return u, err
}

// FormatarUSD escreve micro-dólares como «0,12» (duas casas, vírgula).
func FormatarUSD(micro int64) string {
	c := (micro + 5_000) / 10_000 // centavos de dólar
	return fmt.Sprintf("%d,%02d", c/100, c%100)
}

// GastoDaOrigemHoje é o gasto de hoje (acertado mais as reservas correndo) de uma origem só, em micro-dólares. Serve a quem quer um
// sub-teto próprio dentro do teto da empresa (as respostas automáticas ao cliente não podem esgotar o teto do Assistente da equipe).
func (l *Ledger) GastoDaOrigemHoje(ctx context.Context, origem string) (int64, error) {
	var soma int64
	err := l.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		var dia string
		if e = tx.QueryRow(ctx, `SELECT `+sqlDia+`::text`).Scan(&dia); e != nil {
			return
		}
		soma, _, e = gasto(ctx, tx, dimOrigem, origem, dia)
		return
	})
	return soma, err
}
