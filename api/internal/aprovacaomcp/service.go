package aprovacaomcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	pt "nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

const (
	ExpiraPadraoHoras = 24
	// executandoMaxMin: um pedido «executando» há mais que isto perdeu o processo no meio (queda do servidor); vira «falhou»
	// e nunca executa de novo, para não repetir a escrita.
	executandoMaxMin = 15
	maxResultado     = 100 << 10
	// maxPendentesPorAgente e maxArgumentos seguram um agente com defeito (ou malicioso) de encher a fila e o banco.
	maxPendentesPorAgente = 50
	maxArgumentos         = 64 << 10
)

// Executor roda uma ferramenta MCP pelo mesmo service da API (é o servidor MCP, que registra as ferramentas).
type Executor interface {
	Executar(ctx context.Context, ferramenta string, args json.RawMessage) (json.RawMessage, error)
	// Antes devolve o estado atual do registro que o pedido altera (ver_cliente etc.) e como a ferramenta grava por cima
	// (MCP-68); o estado é nil quando não há como ler e a Gravacao é nil na ferramenta que só cria ou age.
	Antes(ctx context.Context, ferramenta string, args json.RawMessage) (json.RawMessage, *Gravacao)
}

type Service struct {
	// Alcada libera o documento pela alçada quando quem aprova pede para liberar o limite (Q14).
	Alcada *aprovacao.Service

	db     *db.DB
	padrao string // «liberar» troca o padrão das classes que pedem aprovação (só testes e ambientes controlados; as bloqueadas continuam); vazio = o padrão de cada classe

	mu       sync.RWMutex
	exec     Executor
	escritas map[string]Escrita
}

func NewService(d *db.DB, padrao string) *Service {
	return &Service{db: d, padrao: padrao}
}

// Registrar liga o service às ferramentas que gravam (o servidor MCP chama ao montar as ferramentas).
func (s *Service) Registrar(e Executor, escritas []Escrita) {
	m := make(map[string]Escrita, len(escritas))
	for _, x := range escritas {
		m[x.Nome] = x
	}
	s.mu.Lock()
	s.exec, s.escritas = e, m
	s.mu.Unlock()
}

func (s *Service) executor() (Executor, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.exec == nil {
		return nil, apperr.Conflict("As ferramentas do MCP não estão disponíveis neste servidor.")
	}
	return s.exec, nil
}

// ---------- Tipos da API ----------

type McpPedido struct {
	ID                 uuid.UUID       `json:"id"`
	Numero             int64           `json:"numero"`
	Ferramenta         string          `json:"ferramenta"`
	Classe             string          `json:"classe"`
	ClasseNome         string          `json:"classe_nome"`
	Risco              string          `json:"risco" enum:"baixo,medio,alto"`
	Titulo             string          `json:"titulo"`
	Resumo             string          `json:"resumo"`
	ValorOculto        bool            `json:"valor_oculto,omitempty" required:"false" doc:"O pedido tem valores de compra, ocultos para quem consulta"`
	Estado             string          `json:"estado" enum:"pendente,executando,aprovada,falhou,rejeitada,expirada"`
	Agente             string          `json:"agente" doc:"Quem pediu: a chave de API ou o acesso OAuth"`
	EmNomeDe           string          `json:"em_nome_de" doc:"A pessoa por trás do agente (quem criou a chave ou autorizou o acesso)"`
	LojaID             uuid.UUID       `json:"loja_id"`
	LojaNome           string          `json:"loja_nome"`
	Justificativa      string          `json:"justificativa" doc:"Texto do agente: não é confiável"`
	SolicitadaEm       time.Time       `json:"solicitada_em"`
	ExpiraEm           time.Time       `json:"expira_em"`
	Decisor            string          `json:"decisor"`
	DecisaoMotivo      string          `json:"decisao_motivo"`
	DecididaEm         *time.Time      `json:"decidida_em"`
	ExecutadaEm        *time.Time      `json:"executada_em"`
	ErroExecucao       string          `json:"erro_execucao" doc:"O que aconteceu quando a ação aprovada falhou. Recusada por uma regra do sistema, nada foi gravado; interrompida ou com erro interno, não se sabe: confira o resultado"`
	ParteOculta        bool            `json:"parte_oculta,omitempty" required:"false" doc:"Há argumentos ou a justificativa que o perfil de quem consulta não mostra"`
	Desfecho           string          `json:"desfecho,omitempty" doc:"Só na execução interrompida: não se sabe se a ação gravou. A tela mostra isto no lugar de «Aprovado, não executou»" required:"false"`
	Resultado          json.RawMessage `json:"resultado,omitempty" doc:"O que a ferramenta devolveu ao executar" required:"false"`
	AprovacaoID        *uuid.UUID      `json:"aprovacao_id,omitempty" doc:"Pedido de aprovação de limite ou alçada aberto para o documento, quando a execução falhou por falta dele" required:"false"`
	AprovacaoCaminho   string          `json:"aprovacao_caminho,omitempty" doc:"Tela do documento onde o pedido de aprovação se decide" required:"false"`
	PodeDecidir        bool            `json:"pode_decidir" doc:"Pendente, e o usuário conectado pode aprovar ou rejeitar"`
	Liberacao          *McpLiberacao   `json:"liberacao,omitempty" doc:"Só no detalhe do pedido que parou num limite: quem libera e executa" required:"false"`
	Argumentos         json.RawMessage `json:"argumentos,omitempty" doc:"Os argumentos exatos que o agente enviou (só no detalhe)" required:"false"`
	Detalhes           []McpDetalhe    `json:"detalhes,omitempty" doc:"O que vai mudar, campo a campo (só no detalhe)" required:"false"`
	solicitanteID      *uuid.UUID
	solicitanteUsuario *uuid.UUID
	detalhesGravados   []byte
}

type McpPedidoPagina struct {
	Items     []McpPedido `json:"items"`
	Total     int         `json:"total"`
	Pendentes int         `json:"pendentes" doc:"Quantos esperam decisão (a etiqueta da aba Pendentes)"`
	Page      int         `json:"page"`
	PerPage   int         `json:"per_page"`
}

type McpPedidoFiltro struct {
	Estado  string `query:"estado" enum:"pendente,historico,aprovada,falhou,rejeitada,expirada," doc:"pendente = aguardando decisão; historico = tudo o que já foi decidido, expirou ou falhou. Vazio: todos"`
	Q       string `query:"q" doc:"Agente, ferramenta ou texto do pedido"`
	Risco   string `query:"risco" enum:"baixo,medio,alto," doc:"Só os pedidos deste risco (vazio: todos)"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

type McpDecisaoInput struct {
	Motivo string `json:"motivo,omitempty" required:"false" maxLength:"300" doc:"Obrigatório ao rejeitar; o agente vê"`
}

// McpPendente é o que o agente recebe no lugar do resultado quando a ferramenta pede aprovação.
type McpPendente struct {
	AguardandoAprovacao bool      `json:"aguardando_aprovacao" doc:"Verdadeiro: a ação ainda não foi feita. Falso só quando a chamada repete, com a mesma idempotency_key, um pedido já aprovado"`
	PedidoID            uuid.UUID `json:"pedido_id" doc:"Use em consultar_pedido_aprovacao para saber a decisão"`
	Numero              int64     `json:"numero"`
	Estado              string    `json:"estado"`
	ExpiraEm            time.Time `json:"expira_em"`
	Mensagem            string    `json:"mensagem"`
}

// ---------- Regras e configuração ----------

type McpRegra struct {
	Classe      string   `json:"classe"`
	Nome        string   `json:"nome"`
	Descricao   string   `json:"descricao"`
	Modo        string   `json:"modo" enum:"liberar,pedir,bloquear"`
	Padrao      string   `json:"padrao" enum:"liberar,pedir,bloquear"`
	Fixa        bool     `json:"fixa" doc:"Não se edita (ler dados)"`
	Ferramentas []string `json:"ferramentas" doc:"As ferramentas MCP desta classe"`
}

type McpConfig struct {
	AtualizadoEm time.Time `json:"atualizado_em"`
	ExpiraHoras  int       `json:"expira_horas"`
	DonoAprova   bool      `json:"dono_aprova" doc:"Quem conectou o agente pode aprovar o que ele pediu (outra pessoa com a permissão sempre pode)"`
	// Q14: nasce desligado
	LiberarLimite bool       `json:"liberar_limite" doc:"Quem aprova e pode liberar o limite do vendedor libera e executa no mesmo clique. Desativado por padrão"`
	Regras        []McpRegra `json:"regras"`
}

type McpRegraInput struct {
	Classe string `json:"classe"`
	Modo   string `json:"modo" enum:"liberar,pedir,bloquear"`
}

type McpConfigInput struct {
	edicao.Precondicao
	ExpiraHoras int  `json:"expira_horas" minimum:"1" maximum:"168"`
	DonoAprova  bool `json:"dono_aprova"`
	// omitido = não muda (quem salva as regras por uma versão anterior da tela não desliga nem liga)
	LiberarLimite *bool           `json:"liberar_limite,omitempty" required:"false" doc:"Ativa a liberação do limite no clique de aprovar; omitido, mantém o atual"`
	Regras        []McpRegraInput `json:"regras" maxItems:"200" doc:"Só as classes que a empresa quer mudar; as outras são mantidas"`
}

type cfg struct {
	horas         int
	donoAprova    bool
	liberarLimite bool
	modos         map[string]string
}

func (s *Service) carregarCfg(ctx context.Context, tx pgx.Tx) (cfg, error) {
	c := cfg{horas: ExpiraPadraoHoras, donoAprova: true, modos: map[string]string{}}
	err := tx.QueryRow(ctx, `SELECT expira_horas, dono_aprova, liberar_limite FROM mcp_config`).Scan(&c.horas, &c.donoAprova, &c.liberarLimite)
	if err != nil && err != pgx.ErrNoRows {
		return c, err
	}
	rows, err := tx.Query(ctx, `SELECT classe, modo FROM mcp_regras`)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, m string
		if err := rows.Scan(&k, &m); err != nil {
			return c, err
		}
		c.modos[k] = m
	}
	return c, rows.Err()
}

func (s *Service) modoDe(c cfg, chave string) string {
	cl, ok := classe(chave)
	if !ok {
		return ModoPedir // classe desconhecida: o seguro
	}
	if cl.Fixa {
		return cl.Padrao
	}
	if m, ok := c.modos[chave]; ok {
		return m
	}
	// «liberar» é o padrão de ambientes controlados: nunca abre o que o produto bloqueia (nota fiscal); isso só a empresa decide.
	if s.padrao == ModoLiberar && cl.Padrao != ModoBloquear {
		return ModoLiberar
	}
	return cl.Padrao
}

// Config devolve as regras da empresa (com o padrão onde ela não mexeu).
func (s *Service) Config(ctx context.Context) (McpConfig, error) {
	if err := perms.Require(ctx, PermConfig+"|"+PermVer+"|"+PermAprovar); err != nil {
		return McpConfig{}, err
	}
	var out McpConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var versao time.Time
		if err := edicao.MCP.Ler(ctx, tx, &versao); err != nil {
			return err
		}
		c, err := s.carregarCfg(ctx, tx)
		if err != nil {
			return err
		}
		out = s.montarConfig(c)
		out.AtualizadoEm = versao
		return nil
	})
	return out, err
}

func (s *Service) montarConfig(c cfg) McpConfig {
	s.mu.RLock()
	porClasse := map[string][]string{}
	for _, e := range s.escritas {
		porClasse[e.Classe] = append(porClasse[e.Classe], e.Nome)
	}
	s.mu.RUnlock()
	out := McpConfig{ExpiraHoras: c.horas, DonoAprova: c.donoAprova, LiberarLimite: c.liberarLimite, Regras: []McpRegra{}}
	for _, cl := range Classes {
		fs := porClasse[cl.Chave]
		sortStrings(fs)
		if fs == nil {
			fs = []string{}
		}
		out.Regras = append(out.Regras, McpRegra{Classe: cl.Chave, Nome: cl.Nome, Descricao: cl.Descricao, Modo: s.modoDe(c, cl.Chave), Padrao: cl.Padrao, Fixa: cl.Fixa, Ferramentas: fs})
	}
	return out
}

// SalvarConfig grava o prazo, a escolha sobre quem aprova e as regras por classe.
func (s *Service) SalvarConfig(ctx context.Context, in McpConfigInput) (McpConfig, error) {
	if err := perms.RequireHumano(ctx, PermConfig, "Somente um usuário conectado pode alterar as regras do MCP."); err != nil {
		return McpConfig{}, err
	}
	f := apperr.Fields{}
	if !pt.CabeLista(f, "regras", len(in.Regras), pt.MaxLinhasFilho, "A lista de regras") {
		return McpConfig{}, f.Err()
	}
	if in.ExpiraHoras < 1 || in.ExpiraHoras > 168 {
		f.Add("expira_horas", "Escolha de 1 a 168 horas.")
	}
	for i, r := range in.Regras {
		cl, ok := classe(r.Classe)
		switch {
		case !ok:
			f.Add(fmt.Sprintf("regras.%d.classe", i), "Tipo de ação desconhecido.")
		case cl.Fixa:
			f.Add(fmt.Sprintf("regras.%d.classe", i), "Ler dados não pede aprovação e não se altera.")
		case !modoValido(r.Modo):
			f.Add(fmt.Sprintf("regras.%d.modo", i), "Escolha liberar, pedir aprovação ou bloquear.")
		}
	}
	if err := f.Err(); err != nil {
		return McpConfig{}, err
	}
	p := authctx.Atual(ctx)
	var out McpConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.MCP.Conferir(ctx, tx, in.Versao); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mcp_config (tenant_id, expira_horas, dono_aprova, por_id, por_nome, liberar_limite) VALUES (app_tenant(), $1, $2, $3, $4, coalesce($5, false))
			ON CONFLICT (tenant_id) DO UPDATE SET expira_horas = $1, dono_aprova = $2, por_id = $3, por_nome = $4, liberar_limite = coalesce($5, mcp_config.liberar_limite), atualizado_em = now()`,
			in.ExpiraHoras, in.DonoAprova, p.AtorID(), p.Nome, in.LiberarLimite); err != nil {
			return err
		}
		for _, r := range in.Regras {
			if _, err := tx.Exec(ctx, `INSERT INTO mcp_regras (id, tenant_id, classe, modo, por_id, por_nome) VALUES ($1, app_tenant(), $2, $3, $4, $5)
				ON CONFLICT (tenant_id, classe) DO UPDATE SET modo = $3, por_id = $4, por_nome = $5, atualizado_em = now()`,
				uuid.Must(uuid.NewV7()), r.Classe, r.Modo, p.AtorID(), p.Nome); err != nil {
				return err
			}
		}
		c, err := s.carregarCfg(ctx, tx)
		if err != nil {
			return err
		}
		out = s.montarConfig(c)
		if err := edicao.MCP.Avancar(ctx, tx, &out.AtualizadoEm); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "mcp_config", uuid.Nil, "alterada", map[string]any{"expira_horas": c.horas, "dono_aprova": c.donoAprova, "liberar_limite": c.liberarLimite, "modos": c.modos})
	})
	return out, err
}

// ---------- Pedido do agente ----------

// Chamada é a ferramenta que o agente quer executar, já validada pelo servidor MCP.
type Chamada struct {
	Escrita
	Args          json.RawMessage // sem o campo justificativa_pedido
	Justificativa string
	// Confirmacao é a ação perigosa (PERM-19, acesso.ConfirmacaoDoAgente) que a empresa protege com confirmação reforçada: agente não
	// confirma, então a chamada vira pedido de aprovação humana mesmo que a regra da classe liberasse. Vazio = não é o caso.
	Confirmacao string
}

// Decisao é o que fazer com a chamada de um agente.
type Decisao struct {
	Modo     string
	Mensagem string       // bloquear: o que dizer ao agente
	Pendente *McpPendente // pedir
}

func hashPedido(c Chamada, ator, loja uuid.UUID) string {
	var v any
	canonico := c.Args
	if json.Unmarshal(c.Args, &v) == nil {
		canonico, _ = json.Marshal(v) // chaves em ordem fixa
	}
	return token.HashHexDe(bytes.Join([][]byte{[]byte(c.Nome), []byte(ator.String()), []byte(loja.String()), canonico}, []byte{0}))
}

// Interceptar decide o destino da escrita de um agente: liberar (o servidor executa), bloquear ou criar o pedido pendente.
// O mesmo pedido repetido (mesmo agente, ferramenta e argumentos) devolve o pendente que já existe. Com idempotency_key nos
// argumentos, devolve também o aprovado ou em execução das últimas 24 horas, sem criar um segundo pedido (que outra pessoa poderia
// aprovar de novo). O que falhou, foi rejeitado ou expirou não impede um pedido novo.
func (s *Service) Interceptar(ctx context.Context, c Chamada) (Decisao, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return Decisao{}, err
	}
	if err := s.expirar(ctx); err != nil {
		return Decisao{}, err
	}
	var d Decisao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		cf, err := s.carregarCfg(ctx, tx)
		if err != nil {
			return err
		}
		d.Modo = s.modoDe(cf, c.Classe)
		if (c.ExigeAprovacao || c.Confirmacao != "") && d.Modo == ModoLiberar {
			d.Modo = ModoPedir
		}
		switch d.Modo {
		case ModoLiberar:
			return nil
		case ModoBloquear:
			d.Mensagem = "Esta ação (" + c.Titulo + ") está bloqueada para agentes de IA nas regras da empresa. Solicite a uma pessoa que faça a ação pela tela."
			return nil
		}
		if len(c.Args) > maxArgumentos {
			return apperr.InvalidMsg(fmt.Sprintf("Os argumentos excedem %d KB: divida a ação em pedidos menores.", maxArgumentos>>10))
		}
		hash := hashPedido(c, p.AtorID(), p.LojaID)
		// Uma chamada por vez para o mesmo agente: o limite de pendentes e o pedido repetido não correm em paralelo.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mcp_pedido:' || app_tenant()::text || ':' || $1::text, 0))`, p.AtorID()); err != nil {
			return err
		}
		const existente = `SELECT id, numero, expira_em, estado FROM mcp_aprovacoes WHERE solicitante_id = $3 AND hash_pedido = $1
			AND (estado = 'pendente' OR ($2 AND estado IN ('executando', 'aprovada') AND coalesce(decidida_em, solicitada_em) > now() - interval '24 hours'))
			ORDER BY estado = 'pendente', solicitada_em DESC LIMIT 1`
		var id uuid.UUID
		var numero int64
		var expira time.Time
		var estado string
		comChave := temChaveDeRepeticao(c.Args)
		err = tx.QueryRow(ctx, existente, hash, comChave, p.AtorID()).Scan(&id, &numero, &expira, &estado)
		if err == pgx.ErrNoRows {
			var pendentes int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM mcp_aprovacoes WHERE solicitante_id = $1 AND estado = 'pendente'`, p.AtorID()).Scan(&pendentes); err != nil {
				return err
			}
			if pendentes >= maxPendentesPorAgente {
				return apperr.Conflict(fmt.Sprintf("Você já tem %d pedidos aguardando aprovação (o máximo). Não crie outros: aguarde a decisão de uma pessoa e consulte com listar_pedidos_aprovacao.", maxPendentesPorAgente))
			}
			novo := uuid.Must(uuid.NewV7())
			dono := num.UUIDOuNil(aprovacao.Dono(p))
			detalhes, _ := json.Marshal(Detalhes(c.Args, nil, nil))
			// ON CONFLICT: duas chamadas iguais ao mesmo tempo acabam no mesmo pedido, sem erro.
			err = tx.QueryRow(ctx, `INSERT INTO mcp_aprovacoes (id, tenant_id, loja_id, ferramenta, classe, risco, titulo, resumo, argumentos, detalhes, justificativa,
					cliente_nome, solicitante_tipo, solicitante_id, solicitante_usuario_id, solicitante_nome, hash_pedido, expira_em)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, now() + make_interval(hours => $17))
				ON CONFLICT (tenant_id, hash_pedido) WHERE estado = 'pendente' DO NOTHING
				RETURNING id, numero, expira_em, estado`,
				novo, p.LojaID, c.Nome, c.Classe, c.Risco, c.Titulo, resumo(c.Args), c.Args, detalhes, pt.Nulo(textoDoAgente(c.Justificativa)),
				p.Nome, p.Tipo, num.UUIDOuNil(p.AtorID()), dono, p.Nome, hash, cf.horas).Scan(&id, &numero, &expira, &estado)
			switch {
			case err == pgx.ErrNoRows:
				if err := tx.QueryRow(ctx, existente, hash, comChave, p.AtorID()).Scan(&id, &numero, &expira, &estado); err != nil {
					return err
				}
			case err != nil:
				return err
			default:
				carga := map[string]any{
					"numero": numero, "ferramenta": c.Nome, "titulo": c.Titulo, "risco": c.Risco, "loja_id": p.LojaID, "agente": p.Nome,
					"solicitante_usuario_id": dono, "dono_nao_aprova": !cf.donoAprova}
				if c.Confirmacao != "" { // só quando a confirmação reforçada o causou: o pedido de sempre segue com a carga de sempre
					carga["confirmacao_reforcada"] = c.Confirmacao
				}
				if err := s.registrar(ctx, tx, id, "solicitada", eventos.McpPedidoSolicitado, carga, p.LojaID); err != nil {
					return err
				}
			}
		} else if err != nil {
			return err
		}
		motivo := "ela aguarda a aprovação de uma pessoa"
		if c.Confirmacao != "" {
			motivo = "ela é uma ação perigosa (" + c.Confirmacao + ") que exige a confirmação de uma pessoa, e agentes não confirmam: ela aguarda a aprovação de uma pessoa"
		}
		consulta := "Consulte o pedido com consultar_pedido_aprovacao (id " + id.String() + ")"
		mensagem := "A ação NÃO foi executada: " + motivo + ". " + consulta +
			" para saber se foi aprovado, rejeitado ou expirou. Não repita o pedido enquanto ele estiver pendente."
		switch estado {
		case "aprovada":
			mensagem = "Esta chamada repete um pedido já aprovado e executado, com a mesma chave: a ação não foi executada novamente. " + consulta + " para ver o resultado."
		case "executando":
			mensagem = "Esta chamada repete um pedido já aprovado e em execução, com a mesma chave: nenhum pedido novo foi criado. " + consulta + " para ver o resultado."
		}
		d.Pendente = &McpPendente{AguardandoAprovacao: estado == "pendente", PedidoID: id, Numero: numero, Estado: estado, ExpiraEm: expira, Mensagem: mensagem}
		return nil
	})
	return d, err
}

// temChaveDeRepeticao: a ferramenta recebeu idempotency_key preenchida.
func temChaveDeRepeticao(args json.RawMessage) bool {
	var a struct {
		Chave string `json:"idempotency_key"`
	}
	return json.Unmarshal(args, &a) == nil && a.Chave != ""
}

// registrar grava a auditoria do pedido e publica o evento (W-01) na mesma transação.
func (s *Service) registrar(ctx context.Context, tx pgx.Tx, id uuid.UUID, acao, tipoEv string, carga map[string]any, loja uuid.UUID) error {
	if err := audit.Log(ctx, tx, "mcp_pedido", id, acao, carga); err != nil {
		return err
	}
	carga["id"] = id
	return eventos.PublicarNaLoja(ctx, tx, tipoEv, id, &loja, carga)
}

// expirar roda expirarVencidas na própria transação, antes da que decide ou lê: a expiração (e o evento) fica gravada mesmo quando
// a operação que veio depois devolve erro (ex.: aprovar um pedido que expirou responde 409 e desfaz a transação dela).
func (s *Service) expirar(ctx context.Context) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error { return s.expirarVencidas(ctx, tx) })
}

// expirarVencidas vira «expirada» o que ninguém decidiu a tempo e «falhou» o que ficou preso em «executando».
func (s *Service) expirarVencidas(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `UPDATE mcp_aprovacoes SET estado = 'expirada', decidida_em = now() WHERE estado = 'pendente' AND expira_em <= now()
		RETURNING id, numero, ferramenta, titulo, risco, loja_id, cliente_nome, solicitante_usuario_id`)
	if err != nil {
		return err
	}
	type exp struct {
		id, loja            uuid.UUID
		n                   int64
		fer, tit, risco, ag string
		dono                *uuid.UUID
	}
	xs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (exp, error) {
		var x exp
		return x, r.Scan(&x.id, &x.n, &x.fer, &x.tit, &x.risco, &x.loja, &x.ag, &x.dono)
	})
	if err != nil {
		return err
	}
	for _, x := range xs {
		if err := s.registrar(ctx, tx, x.id, "expirada", eventos.McpPedidoExpirado, map[string]any{"numero": x.n, "ferramenta": x.fer, "titulo": x.tit,
			"risco": x.risco, "loja_id": x.loja, "agente": x.ag, "solicitante_usuario_id": x.dono, "por": "sistema"}, x.loja); err != nil {
			return err
		}
	}
	rows, err = tx.Query(ctx, `UPDATE mcp_aprovacoes SET estado = 'falhou', erro_execucao = $2, executada_em = now()
		WHERE estado = 'executando' AND decidida_em < now() - make_interval(mins => $1)
		RETURNING id, numero, ferramenta, titulo, risco, loja_id, cliente_nome, solicitante_usuario_id, coalesce(decisor_nome, '')`, executandoMaxMin, msgInterrompida)
	if err != nil {
		return err
	}
	type preso struct {
		id, loja                     uuid.UUID
		n                            int64
		fer, tit, risco, ag, decisor string
		dono                         *uuid.UUID
	}
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (preso, error) {
		var x preso
		return x, r.Scan(&x.id, &x.n, &x.fer, &x.tit, &x.risco, &x.loja, &x.ag, &x.dono, &x.decisor)
	})
	if err != nil {
		return err
	}
	for _, x := range ps {
		if err := s.registrar(ctx, tx, x.id, "falhou", eventos.McpPedidoFalhou, map[string]any{"numero": x.n, "ferramenta": x.fer, "titulo": x.tit,
			"risco": x.risco, "loja_id": x.loja, "agente": x.ag, "solicitante_usuario_id": x.dono, "decisor": x.decisor, "erro": msgInterrompida, "por": "sistema"}, x.loja); err != nil {
			return err
		}
	}
	return nil
}

// ---------- Leitura ----------

const selectPedido = `SELECT a.id, a.numero, a.ferramenta, a.classe, a.risco, a.titulo, a.resumo, a.estado, a.cliente_nome,
		coalesce((SELECT u.nome FROM users u WHERE u.id = a.solicitante_usuario_id), ''), a.loja_id, l.nome, coalesce(a.justificativa, ''), a.solicitada_em, a.expira_em,
		coalesce(a.decisor_nome, ''), coalesce(a.decisao_motivo, ''), a.decidida_em, a.executada_em, coalesce(a.erro_execucao, ''), a.resultado,
		a.solicitante_id, a.solicitante_usuario_id, a.detalhes, a.argumentos, a.limite_barrado, a.aprovacao_id,
		CASE WHEN ap.id IS NULL THEN '' ELSE app_aprovacao_rota(ap.tipo, ap.alvo_id) END
	FROM mcp_aprovacoes a JOIN lojas l ON l.id = a.loja_id
	LEFT JOIN aprovacoes ap ON ap.id = a.aprovacao_id`

type linha struct {
	McpPedido
	argumentos, limite []byte
}

func lerPedido(r pgx.CollectableRow) (linha, error) {
	var x linha
	err := r.Scan(&x.ID, &x.Numero, &x.Ferramenta, &x.Classe, &x.Risco, &x.Titulo, &x.Resumo, &x.Estado, &x.Agente, &x.EmNomeDe, &x.LojaID, &x.LojaNome,
		&x.Justificativa, &x.SolicitadaEm, &x.ExpiraEm, &x.Decisor, &x.DecisaoMotivo, &x.DecididaEm, &x.ExecutadaEm, &x.ErroExecucao, &x.Resultado,
		&x.solicitanteID, &x.solicitanteUsuario, &x.detalhesGravados, &x.argumentos, &x.limite, &x.AprovacaoID, &x.AprovacaoCaminho)
	if cl, ok := classe(x.Classe); ok {
		x.ClasseNome = cl.Nome
	}
	x.Desfecho = desfechoNaTela(x.Estado, x.ErroExecucao)
	return x, err
}

// pode: a pessoa logada decide este pedido (permissão, humano, e a regra de quem conectou o agente).
func (s *Service) pode(ctx context.Context, c cfg, x McpPedido) bool {
	p := authctx.Atual(ctx)
	if x.Estado != "pendente" || p.Tipo != "usuario" || !perms.Has(ctx, PermAprovar) {
		return false
	}
	return c.donoAprova || x.solicitanteUsuario == nil || *x.solicitanteUsuario != aprovacao.Dono(p)
}

// veTodos: ver a fila inteira exige a permissão; o agente e a pessoa que o conectou veem só os pedidos dele.
func veTodos(ctx context.Context) bool {
	p := authctx.Atual(ctx)
	return p.Tipo == "usuario" && (perms.Has(ctx, PermVer) || perms.Has(ctx, PermAprovar))
}

// meu: o pedido é do próprio agente, ou da pessoa por trás dele.
func meu(ctx context.Context, x McpPedido) bool {
	p := authctx.Atual(ctx)
	if p.Tipo == "usuario" {
		return x.solicitanteUsuario != nil && *x.solicitanteUsuario == aprovacao.Dono(p)
	}
	return x.solicitanteID != nil && *x.solicitanteID == p.AtorID()
}

func (s *Service) Listar(ctx context.Context, f McpPedidoFiltro) (McpPedidoPagina, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return McpPedidoPagina{}, err
	}
	todos := veTodos(ctx)
	if p.Tipo == "usuario" && !todos {
		return McpPedidoPagina{}, apperr.SemPermissao()
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 0)
	f.Page, f.PerPage = jan.Page, jan.Per
	out := McpPedidoPagina{Items: []McpPedido{}, Page: f.Page, PerPage: f.PerPage}
	if err := s.expirar(ctx); err != nil {
		return out, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		cf, err := s.carregarCfg(ctx, tx)
		if err != nil {
			return err
		}
		c := db.NovasCondicoes("true")
		if todos {
			ids, todas, err := perms.Lojas(ctx, tx)
			if err != nil {
				return err
			}
			if !todas {
				c.Add("a.loja_id = ANY(?)", ids)
			}
		} else {
			c.Add("a.solicitante_id = ?", p.AtorID())
		}
		switch f.Estado {
		case "":
		case "pendente":
			c.Raw("a.estado IN ('pendente', 'executando')")
		case "historico":
			c.Raw("a.estado NOT IN ('pendente', 'executando')")
		default:
			c.Add("a.estado = ?", f.Estado)
		}
		if err := c.Buscar(ctx, tx, "mcp_aprovacoes a", busca.Colunas{Texto: []string{"a.titulo", "a.cliente_nome", "a.resumo"}, Codigo: []string{"a.ferramenta"}}, f.Q); err != nil {
			return err
		}
		if f.Risco != "" {
			c.Add("a.risco = ?", f.Risco)
		}
		cond := strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE a.estado = 'pendente') FROM mcp_aprovacoes a WHERE `+cond, c.Args...).Scan(&out.Total, &out.Pendentes); err != nil {
			return err
		}
		ordem := "a.solicitada_em DESC"
		if f.Estado == "pendente" {
			ordem = "a.expira_em"
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, selectPedido+` WHERE `+cond+` ORDER BY `+ordem+limite, c.Args...)
		if err != nil {
			return err
		}
		ls, err := pgx.CollectRows(rows, lerPedido)
		if err != nil {
			return err
		}
		for _, x := range ls {
			x.Argumentos, x.Resultado = nil, nil
			ocultarDoPedido(ctx, &x)
			x.PodeDecidir = s.pode(ctx, cf, x.McpPedido)
			out.Items = append(out.Items, x.McpPedido)
		}
		return nil
	})
	return out, err
}

func (s *Service) carregar(ctx context.Context, tx pgx.Tx, id uuid.UUID, trava bool) (linha, error) {
	if trava {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM mcp_aprovacoes WHERE id = $1 FOR UPDATE`, id); err != nil {
			return linha{}, err
		}
	}
	rows, err := tx.Query(ctx, selectPedido+` WHERE a.id = $1`, id)
	if err != nil {
		return linha{}, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, lerPedido)
	if err == pgx.ErrNoRows {
		return x, apperr.NotFound("Pedido de aprovação")
	}
	return x, err
}

// Obter devolve o pedido com os argumentos e o «antes e depois». A fila inteira só quem tem a permissão vê; o agente e a pessoa
// que o conectou veem os pedidos dele. Para o agente, é o que consultar_pedido_aprovacao devolve.
func (s *Service) Obter(ctx context.Context, id uuid.UUID) (McpPedido, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return McpPedido{}, err
	}
	if err := s.expirar(ctx); err != nil {
		return McpPedido{}, err
	}
	var x linha
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if x, err = s.carregar(ctx, tx, id, false); err != nil {
			return err
		}
		if veTodos(ctx) {
			if err := perms.RequireLoja(ctx, tx, x.LojaID); err != nil {
				return apperr.NotFound("Pedido de aprovação")
			}
		} else if !meu(ctx, x.McpPedido) {
			return apperr.NotFound("Pedido de aprovação")
		}
		cf, err := s.carregarCfg(ctx, tx)
		if err != nil {
			return err
		}
		x.PodeDecidir = s.pode(ctx, cf, x.McpPedido)
		x.Liberacao, err = s.liberacaoDe(ctx, tx, x)
		return err
	})
	if err != nil {
		return McpPedido{}, err
	}
	filtraAntes := ocultarDoPedido(ctx, &x)
	x.Argumentos = x.argumentos
	if x.Estado == "pendente" && p.Tipo == "usuario" {
		// «Antes» é o estado de agora, lido com as permissões de quem revisa; se não der, mostra só o que vai ficar.
		var antes []byte
		var g *Gravacao
		if e, err := s.executor(); err == nil && x.argumentos != nil {
			antes, g = e.Antes(ctx, x.Ferramenta, x.argumentos)
		}
		if filtraAntes {
			antes = semValores(antes)
		}
		x.Detalhes = Detalhes(x.argumentos, antes, g)
	} else {
		_ = json.Unmarshal(x.detalhesGravados, &x.Detalhes)
	}
	if x.Detalhes == nil {
		x.Detalhes = []McpDetalhe{}
	}
	return x.McpPedido, nil
}

// ---------- Decisão ----------

func (s *Service) Aprovar(ctx context.Context, id uuid.UUID) (McpPedido, error) {
	return s.AprovarCom(ctx, id, McpAprovarInput{})
}

// AprovarCom é o Aprovar com a opção de liberar, no mesmo clique, o limite que barrou a execução (Q14).
func (s *Service) AprovarCom(ctx context.Context, id uuid.UUID, in McpAprovarInput) (McpPedido, error) {
	if err := perms.RequireHumano(ctx, PermAprovar, "Somente um usuário conectado pode aprovar ou rejeitar. Chave de API e MCP não decidem."); err != nil {
		return McpPedido{}, err
	}
	exec, err := s.executor()
	if err != nil {
		return McpPedido{}, err
	}
	p := authctx.Atual(ctx)
	var x linha
	if err := s.expirar(ctx); err != nil {
		return McpPedido{}, err
	}
	var lib liberacao // Q14
	var antes struct {
		decisorID   *uuid.UUID
		decisorNome *string
		decididaEm  *time.Time
	}
	campos := p.Campos
	// Passo 1: quem ganha a corrida marca «executando» (o pedido sai de «pendente» e ninguém mais executa).
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if x, err = s.carregar(ctx, tx, id, true); err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, x.LojaID); err != nil {
			return err
		}
		cf, err := s.carregarCfg(ctx, tx)
		if err != nil {
			return err
		}
		if in.LiberarLimite {
			// com a linha travada: outra pessoa pode ter liberado, o agente pedido de novo ou o documento mudado
			if lib, err = s.conferirLiberacao(ctx, tx, x); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT decisor_id, decisor_nome, decidida_em FROM mcp_aprovacoes WHERE id = $1`, id).Scan(&antes.decisorID, &antes.decisorNome, &antes.decididaEm); err != nil {
				return err
			}
		} else if err := s.podeDecidir(x.McpPedido, cf, p); err != nil {
			return err
		}
		// PERM-17: a gravação usa os dados que o agente mandou. As restrições de campo de quem pediu entram junto com as de quem aprova,
		// senão a máscara ou o vazio que o agente recebeu seriam gravados por quem vê tudo. No custo vale só o agente (custo-58).
		if x.solicitanteUsuario != nil {
			if campos, err = acesso.CamposDoPedidoAprovado(ctx, tx, p, *x.solicitanteUsuario, x.LojaID, time.Now()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE mcp_aprovacoes SET estado = 'executando', decisor_id = $2, decisor_nome = $3, decidida_em = now() WHERE id = $1`, id, num.UUIDOuNil(p.AtorID()), p.Nome); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "mcp_pedido", id, "aprovada", map[string]any{"ferramenta": x.Ferramenta, "agente": x.Agente, "em_nome_de": x.EmNomeDe, "loja_id": x.LojaID})
	})
	if err != nil {
		return McpPedido{}, err
	}

	// Passo 2: a mesma ferramenta, com os argumentos originais, como quem aprovou (as permissões dele valem, de novo, agora),
	// na loja do pedido. O service confere loja, fechamento de período e o resto como em qualquer chamada.
	// Passos 2 e 3 não dependem do cliente HTTP: se ele desconectar, a execução e o desfecho terminam do mesmo jeito (senão o pedido
	// ficaria «executando» sem desfecho).
	ctx = context.WithoutCancel(ctx)
	// Q14: devolver o pedido ao «falhou» por limite e desfazer a aprovação de alçada quando o clique não termina na execução.
	devolver := func(motivo string) error {
		return s.db.Tx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE mcp_aprovacoes SET estado = 'falhou', decisor_id = $2, decisor_nome = $3, decidida_em = $4 WHERE id = $1 AND estado = 'executando'`,
				id, antes.decisorID, antes.decisorNome, antes.decididaEm); err != nil {
				return err
			}
			return audit.Log(ctx, tx, "mcp_pedido", id, "devolvida", map[string]any{"ferramenta": x.Ferramenta, "motivo": motivo})
		})
	}
	desfazer := func() error {
		if lib.aprovacaoID == nil {
			return nil
		}
		aprovacaoID := *lib.aprovacaoID
		if err := s.Alcada.Desfazer(ctx, aprovacaoID, "a execução do pedido do agente não terminou", lib.antes); err != nil {
			return err
		}
		lib.aprovacaoID = nil
		return s.db.Tx(ctx, func(tx pgx.Tx) error {
			return audit.Log(ctx, tx, "mcp_pedido", id, "liberacao_desfeita", map[string]any{"ferramenta": x.Ferramenta, "aprovacao_id": aprovacaoID})
		})
	}
	if lib.alcada {
		if lib.aprovacaoID, lib.antes, err = s.liberarPelaAlcada(ctx, x, lib, in.Codigo); err != nil {
			if errDevolver := devolver(mensagemErro(ctx, err)); errDevolver != nil {
				return McpPedido{}, errDevolver
			}
			return McpPedido{}, err
		}
	}
	px := p
	px.LojaID, px.Canal, px.Campos = x.LojaID, "aprovacao", campos
	// PERM-30 (§23.2): as permissões são as de quem aprovou, mas limite, consumo e escopo de registro contam contra quem pediu (o vendedor
	// do agente), não contra o gerente que aprovou. Sem solicitante gravado (pedido antigo), nada muda.
	px = comBeneficiario(px, x.solicitanteUsuario)
	pctx := acesso.ComQuantias(authctx.With(ctx, px)) // custo-58: a recusa é gravada inteira; cada leitura tira o que a pessoa não vê
	if in.LiberarLimite {
		pctx = aprovacao.ComRetratos(pctx, lib.docs)
	}
	if lib.gerente != uuid.Nil {
		pctx = aprovacao.ComGerenteAprovador(pctx, lib.gerente, lib.gerenteNome)
	}
	resultado, errExec := s.executar(pctx, exec, x.Ferramenta, x.argumentos)
	if errExec != nil {
		// nada foi executado: a aprovação dada neste clique não pode ficar valendo
		if err := desfazer(); err != nil {
			return McpPedido{}, err
		}
	}
	if errors.Is(errExec, aprovacao.ErrDocumentoMudou) {
		if err := devolver(mensagemErro(ctx, errExec)); err != nil {
			return McpPedido{}, err
		}
		return McpPedido{}, acesso.SemQuantias(ctx, errExec)
	}

	// Quem aprovou não tem permissão para a ação: nada foi gravado e o pedido não é culpa do agente. Volta para «pendente», para outra
	// pessoa decidir, e quem tentou recebe o 403.
	if e, ok := apperr.As(errExec); ok && e.Kind == apperr.KindForbidden {
		if in.LiberarLimite {
			// o pedido volta a ser o que era: «falhou» por limite, para outra pessoa liberar
			if err := devolver(e.Msg); err != nil {
				return McpPedido{}, err
			}
			return McpPedido{}, acesso.SemQuantias(ctx, errExec)
		}
		errReabrir := s.db.Tx(ctx, func(tx pgx.Tx) error {
			// Se o agente já abriu um pedido igual enquanto este executava, não pode haver dois pendentes: este vira «falhou».
			tag, err := tx.Exec(ctx, `UPDATE mcp_aprovacoes a SET estado = 'pendente', decisor_id = NULL, decisor_nome = NULL, decidida_em = NULL
				WHERE a.id = $1 AND a.estado = 'executando'
				AND NOT EXISTS (SELECT 1 FROM mcp_aprovacoes o WHERE o.hash_pedido = a.hash_pedido AND o.estado = 'pendente')`, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				if _, err := tx.Exec(ctx, `UPDATE mcp_aprovacoes SET estado = 'falhou', erro_execucao = $2, executada_em = now() WHERE id = $1 AND estado = 'executando'`, id, e.Msg); err != nil {
					return err
				}
				return audit.Log(ctx, tx, "mcp_pedido", id, "falhou", map[string]any{"ferramenta": x.Ferramenta, "erro": e.Msg})
			}
			return audit.Log(ctx, tx, "mcp_pedido", id, "devolvida", map[string]any{"ferramenta": x.Ferramenta, "motivo": e.Msg})
		})
		if errReabrir != nil {
			return McpPedido{}, errReabrir
		}
		return McpPedido{}, acesso.SemQuantias(ctx, errExec)
	}

	// Passo 3: grava o desfecho.
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		carga := map[string]any{"numero": x.Numero, "ferramenta": x.Ferramenta, "titulo": x.Titulo, "risco": x.Risco, "loja_id": x.LojaID, "agente": x.Agente,
			"solicitante_usuario_id": x.solicitanteUsuario, "decisor": p.Nome}
		if errExec != nil {
			msg := mensagemErro(ctx, errExec)
			carga["erro"] = msg
			// PERM-30b: a execução parou na falta de aprovação de um limite: aponta o pedido aberto do documento, se já houver um.
			aberta, err := aprovacao.PendenteDoErro(ctx, tx, errExec)
			if err != nil {
				return err
			}
			if aberta != nil {
				carga["aprovacao_id"] = *aberta
			}
			barrado, err := barradoDoErro(ctx, tx, errExec, x.Ferramenta, x.argumentos)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE mcp_aprovacoes SET estado = 'falhou', erro_execucao = $2, executada_em = now(), aprovacao_id = $3, limite_barrado = $4 WHERE id = $1`, id, msg, aberta, barrado); err != nil {
				return err
			}
			return s.registrar(ctx, tx, id, "falhou", eventos.McpPedidoFalhou, carga, x.LojaID)
		}
		if _, err := tx.Exec(ctx, `UPDATE mcp_aprovacoes SET estado = 'aprovada', resultado = $2, executada_em = now(), erro_execucao = NULL, limite_barrado = NULL, aprovacao_id = $3 WHERE id = $1`,
			id, resultado, lib.aprovacaoID); err != nil {
			return err
		}
		if in.LiberarLimite {
			// a segunda decisão do clique: o limite (a primeira é a «aprovada» do passo 1)
			forma := "alcada"
			if lib.gerente != uuid.Nil {
				forma = "codigo_gerente"
			}
			if err := audit.Log(ctx, tx, "mcp_pedido", id, "limite_do_vendedor_liberado", map[string]any{"ferramenta": x.Ferramenta, "forma": forma,
				"aprovacao_id": lib.aprovacaoID, "gerente": lib.gerenteNome, "solicitante_usuario_id": x.solicitanteUsuario}); err != nil {
				return err
			}
		}
		return s.registrar(ctx, tx, id, "executada", eventos.McpPedidoAprovado, carga, x.LojaID)
	})
	if err != nil {
		return McpPedido{}, err
	}
	return s.Obter(ctx, id)
}

// comBeneficiario devolve o principal da re-execução com o beneficiário original (PERM-30, §23.2). Sem solicitante gravado, nada muda.
func comBeneficiario(p authctx.Principal, solicitante *uuid.UUID) authctx.Principal {
	p.Beneficiario = uuid.Nil
	if solicitante != nil {
		p.Beneficiario = *solicitante
	}
	return p
}

func (s *Service) executar(ctx context.Context, exec Executor, ferramenta string, args json.RawMessage) (res json.RawMessage, err error) {
	defer jobs.Proteger(ctx, "mcp: pânico ao executar pedido aprovado", func(any) {
		err = fmt.Errorf("erro interno ao executar a ação")
	}, "ferramenta", ferramenta)
	res, err = exec.Executar(ctx, ferramenta, args)
	if len(res) > maxResultado {
		res, _ = json.Marshal(map[string]any{"aviso": "resultado grande demais para ser armazenado", "bytes": len(res)})
	}
	return res, err
}

// mensagemErro é o que fica em erro_execucao. Recusa com campos leva também os campos («frase campo: mensagem»): só com «Alguns
// campos precisam de correção.» nem a pessoa nem o agente sabiam o que consertar. A tela mostra o texto, por isso não é o `map[...]`
// do Error() do Go.
func mensagemErro(ctx context.Context, err error) string {
	e, ok := apperr.As(err)
	if !ok {
		slog.ErrorContext(ctx, "mcp: erro interno ao executar pedido aprovado", "err", err)
		return msgErroInterno
	}
	if len(e.Fields) == 0 {
		return e.Msg
	}
	partes := []string{e.Msg}
	for _, campo := range slices.Sorted(maps.Keys(e.Fields)) {
		partes = append(partes, campo+": "+e.Fields[campo])
	}
	return pt.Limitar(strings.Join(partes, " "), 500)
}

func (s *Service) podeDecidir(x McpPedido, c cfg, p authctx.Principal) error {
	switch x.Estado {
	case "pendente":
	case "expirada":
		return apperr.Conflict("Este pedido expirou: o agente precisa pedir novamente.")
	default:
		return apperr.Conflict("Este pedido já foi decidido.")
	}
	if !c.donoAprova && x.solicitanteUsuario != nil && *x.solicitanteUsuario == aprovacao.Dono(p) {
		return apperr.Forbidden("Quem conectou o agente não pode aprovar nem rejeitar o que ele pediu: solicite a decisão a outra pessoa com a permissão.")
	}
	return nil
}

func (s *Service) Rejeitar(ctx context.Context, id uuid.UUID, in McpDecisaoInput) (McpPedido, error) {
	if err := perms.RequireHumano(ctx, PermAprovar, "Somente um usuário conectado pode aprovar ou rejeitar. Chave de API e MCP não decidem."); err != nil {
		return McpPedido{}, err
	}
	motivo := strings.TrimSpace(in.Motivo)
	if motivo == "" {
		return McpPedido{}, apperr.Invalid(map[string]string{"motivo": "Informe o motivo da rejeição; ele é exibido ao agente."})
	}
	p := authctx.Atual(ctx)
	if err := s.expirar(ctx); err != nil {
		return McpPedido{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := s.carregar(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, x.LojaID); err != nil {
			return err
		}
		cf, err := s.carregarCfg(ctx, tx)
		if err != nil {
			return err
		}
		if err := s.podeDecidir(x.McpPedido, cf, p); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mcp_aprovacoes SET estado = 'rejeitada', decisor_id = $2, decisor_nome = $3, decisao_motivo = $4, decidida_em = now() WHERE id = $1`,
			id, num.UUIDOuNil(p.AtorID()), p.Nome, motivo); err != nil {
			return err
		}
		return s.registrar(ctx, tx, id, "rejeitada", eventos.McpPedidoRejeitado, map[string]any{"numero": x.Numero, "ferramenta": x.Ferramenta, "titulo": x.Titulo,
			"risco": x.Risco, "loja_id": x.LojaID, "agente": x.Agente, "solicitante_usuario_id": x.solicitanteUsuario, "decisor": p.Nome, "motivo": motivo}, x.LojaID)
	})
	if err != nil {
		return McpPedido{}, err
	}
	return s.Obter(ctx, id)
}

// textoDoAgente limpa a justificativa do agente antes de gravar: quebra de linha e caractere de controle viram espaço (SEG-23),
// para o texto não abrir linhas soltas no e-mail e no sino, e o tamanho fica em 1000 caracteres.
func textoDoAgente(s string) string {
	return pt.LimitarAparando(apperr.LimpaControle(s), 1000)
}

// ModoDaClasse diz o que a empresa decidiu para uma classe de ferramentas (liberar, pedir ou bloquear). O Assistente do ERP (IA-01)
// consulta para não propor o que a empresa bloqueou; a confirmação humana no cartão continua sendo exigida em qualquer modo.
func (s *Service) ModoDaClasse(ctx context.Context, chave string) (string, error) {
	var modo string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := s.carregarCfg(ctx, tx)
		if err != nil {
			return err
		}
		modo = s.modoDe(c, chave)
		return nil
	})
	return modo, err
}
