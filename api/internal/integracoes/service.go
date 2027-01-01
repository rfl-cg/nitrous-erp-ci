// Package integracoes é o service da Central de integrações (INT-00): catálogo das integrações, estado de cada uma na empresa,
// conexão por chaves ou OAuth com credenciais cifradas, atividade e sugestões. A tela, a API HTTP e o MCP chamam este mesmo
// service. O Mercado Livre (canais) e o Banco Inter (bancos por API) aparecem por adaptador somente leitura (fontes.go): nada
// deles muda. Plano: docs/modulos/integracoes.md.
package integracoes

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

const (
	PermVer        = "integracoes.ver"
	PermConfigurar = "integracoes.configurar"

	limiteSugestoesDia = 10
	ConexaoAuditoria   = "integracao_conexao"
)

// Service é o service da Central.
type Service struct {
	db    *db.DB
	cofre *Cofre
	agora func() time.Time

	mu          sync.RWMutex
	conectores  map[string]Conector
	oauth       configOAuth
	canalLigado func(canal string) bool // conector do canal ligado neste servidor (credenciais no ambiente)
	admins      map[string]bool         // e-mails (minúsculos) de quem administra o PRODUTO; nunca o administrador de uma empresa
	aoConectar  map[string]func(ctx context.Context, tx pgx.Tx, conexao uuid.UUID, pessoa *uuid.UUID) error
	aoDesligar  map[string]func(ctx context.Context, tx pgx.Tx, conexao uuid.UUID, estado string) error
	aoTrocarSem map[string]func(ctx context.Context, tx pgx.Tx, conexao uuid.UUID) error // troca de chaves sem conta para comparar
}

// New cria o service. cofre pode ser nil (sem a chave mestra): conectar por chaves falha com erro claro, o resto funciona.
func New(d *db.DB, cofre *Cofre) *Service {
	return &Service{db: d, cofre: cofre, agora: time.Now, conectores: map[string]Conector{}, admins: map[string]bool{}}
}

// ComCanais informa quais canais de venda têm conector ligado neste servidor; os cartões com ExigeCredenciais dependem disso.
func (s *Service) ComCanais(ligado func(canal string) bool) {
	s.mu.Lock()
	s.canalLigado = ligado
	s.mu.Unlock()
}

// canalSemCredenciais diz se o cartão é de um canal que exige o aplicativo do Nitrous e o servidor não o tem.
func (s *Service) canalSemCredenciais(m metadado) bool {
	s.mu.RLock()
	ligado := s.canalLigado
	s.mu.RUnlock()
	return m.ExigeCredenciais && ligado != nil && !ligado(m.ProvedorCanal)
}

// Registrar liga um conector ao cartão do catálogo (o ID precisa existir lá e ser de fonte genérica).
func (s *Service) Registrar(c Conector) {
	m, ok := metadadoDe(c.ID())
	if !ok || m.Fonte != FonteGenerica {
		panic("integracoes: conector sem cartão genérico no catálogo: " + c.ID())
	}
	s.mu.Lock()
	s.conectores[c.ID()] = c
	s.mu.Unlock()
}

// AoConectar registra o que o módulo dono do provedor faz, na mesma transação, quando uma conexão OAuth dele é concluída (por exemplo,
// o Google Agenda liga a conexão à pessoa que a fez). pessoa é quem iniciou a conexão (nulo: chave de API).
func (s *Service) AoConectar(provedor string, fn func(ctx context.Context, tx pgx.Tx, conexao uuid.UUID, pessoa *uuid.UUID) error) {
	s.mu.Lock()
	if s.aoConectar == nil {
		s.aoConectar = map[string]func(context.Context, pgx.Tx, uuid.UUID, *uuid.UUID) error{}
	}
	s.aoConectar[provedor] = fn
	s.mu.Unlock()
}

// AoDesconectar registra o que o módulo dono do provedor confere antes de uma pessoa desconectar, na mesma transação: o erro dele
// recusa a desconexão. estado é o da conexão antes de desconectar.
func (s *Service) AoDesconectar(provedor string, fn func(ctx context.Context, tx pgx.Tx, conexao uuid.UUID, estado string) error) {
	s.mu.Lock()
	if s.aoDesligar == nil {
		s.aoDesligar = map[string]func(context.Context, pgx.Tx, uuid.UUID, string) error{}
	}
	s.aoDesligar[provedor] = fn
	s.mu.Unlock()
}

// AntesDeTrocarSemConta registra o que o módulo dono do provedor confere antes de trocar as chaves quando não dá para saber se são da
// mesma conta, na mesma transação: o erro dele recusa a troca. Só confere: nada do que o desconectar faz acontece aqui.
func (s *Service) AntesDeTrocarSemConta(provedor string, fn func(ctx context.Context, tx pgx.Tx, conexao uuid.UUID) error) {
	s.mu.Lock()
	if s.aoTrocarSem == nil {
		s.aoTrocarSem = map[string]func(context.Context, pgx.Tx, uuid.UUID) error{}
	}
	s.aoTrocarSem[provedor] = fn
	s.mu.Unlock()
}

func (s *Service) conector(id string) Conector {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.conectores[id]
}

// DefinirAdminsProduto troca a lista de quem administra o produto (NITROUS_ADMIN_PRODUTO_EMAILS, separada por vírgulas).
func (s *Service) DefinirAdminsProduto(emails []string) {
	m := map[string]bool{}
	for _, e := range emails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			m[e] = true
		}
	}
	s.mu.Lock()
	s.admins = m
	s.mu.Unlock()
}

func (s *Service) listaAdmins() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.admins))
	for e := range s.admins {
		out = append(out, e)
	}
	return out
}

// ---- Tipos ----

// IntegCartao é um cartão da Central.
type IntegCartao struct {
	ID             string     `json:"id" doc:"Identificador da integração (ml, inter, mp, me, serasa…)"`
	Nome           string     `json:"nome"`
	Monograma      string     `json:"monograma"`
	Categoria      string     `json:"categoria" enum:"Financeiro,Logística,E-commerce,Vendas,Gestão,Automação"`
	Selos          []string   `json:"selos"`
	Descricao      string     `json:"descricao"`
	Estado         string     `json:"estado" enum:"conectada,disponivel,erro,em_breve,requer_contrato" doc:"Derivado: conexões da empresa mais a situação do catálogo"`
	EstadoRotulo   string     `json:"estado_rotulo"`
	Aviso          string     `json:"aviso,omitempty" doc:"Linha de atenção (erro, certificado perto de vencer)"`
	UltimaSync     *time.Time `json:"ultima_sync,omitempty"`
	Fonte          string     `json:"fonte" enum:"generica,canais,bancos_api,nativo,arquivo,automacao" doc:"Origem do estado: tabelas da Central ou o módulo de origem (somente leitura)"`
	ConectorPronto bool       `json:"conector_pronto" doc:"Falso: o cartão existe, mas o conector ainda não foi construído"`
	// AguardandoCredenciais: o conector existe, mas o aplicativo do Nitrous no provedor ainda não foi registrado (client id e secret
	// ausentes no ambiente do servidor). A tela mostra «aguardando credenciais» em vez de «Conectar».
	AguardandoCredenciais bool `json:"aguardando_credenciais"`
	Conexoes              int  `json:"conexoes"`
}

type IntegCatalogo struct {
	Items        []IntegCartao `json:"items"`
	Categorias   []string      `json:"categorias"`
	Conectadas   int           `json:"conectadas" doc:"Conectadas, contando as com erro"`
	PedemAtencao int           `json:"pedem_atencao"`
	Disponiveis  int           `json:"disponiveis"`
	AdminProduto bool          `json:"admin_produto" doc:"O usuário está na lista de administradores do produto e vê as sugestões das empresas"`
}

// IntegConexao é uma conexão da empresa com o provedor. Nunca traz credencial.
type IntegConexao struct {
	ID              uuid.UUID      `json:"id"`
	Apelido         string         `json:"apelido"`
	Estado          string         `json:"estado" enum:"conectada,reconectar,erro"`
	Ambiente        string         `json:"ambiente" enum:"producao,sandbox"`
	UltimaSync      *time.Time     `json:"ultima_sync,omitempty"`
	Erro            string         `json:"erro,omitempty"`
	Atencao         string         `json:"atencao,omitempty"`
	ValidoAte       *time.Time     `json:"valido_ate,omitempty"`
	GerenciavelAqui bool           `json:"gerenciavel_aqui" doc:"Falso: testar e desconectar são feitos na tela do módulo de origem"`
	Config          map[string]any `json:"config,omitempty" doc:"Configuração da conexão (ex.: serviços dos Correios); nunca credencial"`
}

type IntegFato struct {
	Rotulo string `json:"rotulo"`
	Valor  string `json:"valor"`
}

type IntegEvento struct {
	Em        time.Time `json:"em"`
	Tipo      string    `json:"tipo"`
	Resultado string    `json:"resultado" enum:"ok,aviso,falhou"`
	Resumo    string    `json:"resumo"`
	Ref       string    `json:"ref,omitempty"`
}

type IntegDetalhe struct {
	IntegCartao
	Autenticacao    string           `json:"autenticacao" enum:"oauth,chaves,certificado,contrato,nativo,em_breve"`
	Faz             []string         `json:"faz"`
	Precisa         []IntegRequisito `json:"precisa"`
	Onde            []IntegOnde      `json:"onde"`
	Guia            []IntegPasso     `json:"guia" doc:"Passo a passo para conectar (plataformas de automação)"`
	Custo           string           `json:"custo,omitempty" sensivel:"custo"`
	Fase            string           `json:"fase,omitempty"`
	RotaConfig      string           `json:"rota_config,omitempty" doc:"Tela de uso e configuração que já existe"`
	RotuloConfig    string           `json:"rotulo_config,omitempty"`
	PodeConfigurar  bool             `json:"pode_configurar" doc:"A pessoa tem integracoes.configurar e a permissão do módulo de origem"`
	Fatos           []IntegFato      `json:"fatos"`
	ConexoesLista   []IntegConexao   `json:"conexoes_lista"`
	Campos          []Campo          `json:"campos" doc:"Formulário de chaves do conector (vazio: OAuth ou sem conector)"`
	Atividade       []IntegEvento    `json:"atividade" doc:"As 8 mais recentes; a lista completa é paginada em /integracoes/{id}/atividade"`
	PermissaoOrigem string           `json:"permissao_origem,omitempty"`
}

func (s *Service) estadoCartao(m metadado, rs []resumo, detalhar bool) IntegCartao {
	c := IntegCartao{ID: m.ID, Nome: m.Nome, Monograma: m.Monograma, Categoria: m.Categoria, Selos: append([]string{}, m.Selos...), Descricao: m.Descricao,
		Fonte: m.Fonte, Conexoes: len(rs)}
	c.ConectorPronto = m.Fonte == FonteCanais || m.Fonte == FonteBancos || m.Fonte == FonteArquivo || m.Fonte == FonteAutomacao || (m.Fonte == FonteGenerica && s.conector(m.ID) != nil)
	if oc, ok := s.conector(m.ID).(ConectorOAuth); ok && m.Fonte == FonteGenerica && !oc.OAuthDisponivel() && len(oc.Campos()) == 0 {
		c.AguardandoCredenciais = true
	}
	if s.canalSemCredenciais(m) {
		c.AguardandoCredenciais = true
	}
	c.Estado = m.Situacao
	if len(rs) > 0 {
		c.Estado = EstConectada
	}
	for _, r := range rs {
		if r.UltimaSync != nil && (c.UltimaSync == nil || r.UltimaSync.After(*c.UltimaSync)) {
			c.UltimaSync = r.UltimaSync
		}
		if r.comErro() && c.Estado != EstErro {
			c.Estado = EstErro
			c.Aviso = "Reconecte para retomar a sincronização"
			if detalhar {
				if r.Estado == "reconectar" {
					c.Aviso = r.Apelido + " precisa reconectar"
				} else if r.Erro != "" {
					c.Aviso = r.Erro
				}
			}
		}
		if c.Aviso == "" && r.Atencao != "" {
			c.Aviso = r.Atencao
		}
	}
	c.EstadoRotulo = rotuloEstado[c.Estado]
	return c
}

// detalharOrigem diz se quem consulta pode ver as contas e a atividade do módulo de origem. Os webhooks são da empresa toda:
// na automação, quem só tem algumas lojas não vê os nomes das assinaturas (como na tela de Webhooks).
func (s *Service) detalharOrigem(ctx context.Context, tx pgx.Tx, m metadado) (bool, error) {
	if m.PermVerOrigem != "" && !perms.Has(ctx, m.PermVerOrigem) {
		return false, nil
	}
	if m.Pessoal && !perms.Has(ctx, PermConfigurar) {
		return false, nil // as contas são de cada pessoa (o e-mail Google dela): só quem administra integrações as lista
	}
	if m.Fonte != FonteAutomacao {
		return true, nil
	}
	falta, err := perms.FaltaAlgumaLoja(ctx, tx)
	return !falta, err
}

// ---- Catálogo e detalhe ----

// Catalogo devolve os cartões com o estado da empresa. Exige integracoes.ver.
func (s *Service) Catalogo(ctx context.Context) (IntegCatalogo, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return IntegCatalogo{}, err
	}
	out := IntegCatalogo{Items: []IntegCartao{}, Categorias: append([]string{}, Categorias...)}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		agora := s.agora()
		vistas, err := lerLojasVistas(ctx, tx)
		if err != nil {
			return err
		}
		for _, m := range catalogo {
			rs, err := resumosDe(ctx, tx, m, agora, vistas)
			if err != nil {
				return err
			}
			detalhar, err := s.detalharOrigem(ctx, tx, m)
			if err != nil {
				return err
			}
			c := s.estadoCartao(m, rs, detalhar)
			out.Items = append(out.Items, c)
			switch c.Estado {
			case EstConectada, EstErro:
				out.Conectadas++
			case EstDisponivel, EstContrato:
				out.Disponiveis++
			}
			if c.Estado == EstErro || (c.Estado == EstConectada && c.Aviso != "") {
				out.PedemAtencao++
			}
		}
		out.AdminProduto, err = s.ehAdminProduto(ctx, tx)
		return err
	})
	return out, err
}

// Detalhe devolve o cartão com o que faz, o que precisa, as conexões e a atividade. Exige integracoes.ver.
func (s *Service) Detalhe(ctx context.Context, id string) (IntegDetalhe, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return IntegDetalhe{}, err
	}
	m, ok := metadadoDe(id)
	if !ok {
		return IntegDetalhe{}, apperr.NotFound("Integração")
	}
	var d IntegDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		detalhar, err := s.detalharOrigem(ctx, tx, m)
		if err != nil {
			return err
		}
		vistas, err := lerLojasVistas(ctx, tx)
		if err != nil {
			return err
		}
		rs, err := resumosDe(ctx, tx, m, s.agora(), vistas)
		if err != nil {
			return err
		}
		d = IntegDetalhe{IntegCartao: s.estadoCartao(m, rs, detalhar), Autenticacao: m.Auth, Guia: nz(m.Guia), Faz: nz(m.Faz), Precisa: nz(m.Precisa), Onde: nz(m.Onde),
			Custo: m.Custo, Fase: m.Fase, RotaConfig: m.RotaConfig, RotuloConfig: m.RotuloConfig, PermissaoOrigem: m.PermOrigem,
			PodeConfigurar: s.podeConfigurar(ctx, m), Campos: []Campo{}, ConexoesLista: []IntegConexao{}, Fatos: []IntegFato{}, Atividade: []IntegEvento{}}
		if c := s.conector(m.ID); c != nil {
			d.Campos = append(d.Campos, c.Campos()...)
		}
		if detalhar {
			_, comConfig := s.conector(m.ID).(ConectorConfig)
			for _, r := range rs {
				if !comConfig {
					r.Config = nil
				}
				d.ConexoesLista = append(d.ConexoesLista, IntegConexao{ID: r.ID, Apelido: r.Apelido, Estado: r.Estado, Ambiente: r.Ambiente, UltimaSync: r.UltimaSync,
					Erro: r.Erro, Atencao: r.Atencao, ValidoAte: r.Validade, GerenciavelAqui: r.Manual, Config: r.Config})
			}
			d.Fatos = fatos(m, rs)
			ev, _, err := s.atividade(ctx, tx, m, db.Janela{Page: 1, Per: 8})
			if err != nil {
				return err
			}
			d.Atividade = ev
		}
		return nil
	})
	return d, err
}

func (s *Service) podeConfigurar(ctx context.Context, m metadado) bool {
	if m.Pessoal {
		return true
	}
	return perms.Has(ctx, PermConfigurar) && (m.PermOrigem == "" || perms.Has(ctx, m.PermOrigem))
}

// nz troca a lista nil por vazia, para o JSON sair como [] e não null.
func nz[T any](x []T) []T {
	if x == nil {
		return []T{}
	}
	return x
}

func fatos(m metadado, rs []resumo) []IntegFato {
	out := []IntegFato{}
	if len(rs) == 0 {
		return out
	}
	var ok, erro int
	var ultima *time.Time
	var validade *time.Time
	for _, r := range rs {
		if r.comErro() {
			erro++
		} else {
			ok++
		}
		if r.UltimaSync != nil && (ultima == nil || r.UltimaSync.After(*ultima)) {
			ultima = r.UltimaSync
		}
		if r.Validade != nil && (validade == nil || r.Validade.Before(*validade)) {
			validade = r.Validade
		}
	}
	conta := strconv.Itoa(len(rs))
	if erro > 0 {
		conta += " (" + texto.Plural(ok, "conectada", "conectadas") + ", " + strconv.Itoa(erro) + " com erro)"
	}
	switch m.Fonte {
	case FonteBancos:
		out = append(out, IntegFato{"Contas", conta}, IntegFato{"Ambiente", rotuloAmbiente(rs[0].Ambiente)})
	default:
		out = append(out, IntegFato{"Conexões", conta})
		if m.Fonte == FonteGenerica {
			out = append(out, IntegFato{"Ambiente", rotuloAmbiente(rs[0].Ambiente)})
		}
	}
	if ultima != nil {
		out = append(out, IntegFato{"Última sincronização", ultima.Format(time.RFC3339)})
	}
	if validade != nil {
		out = append(out, IntegFato{"Certificado válido até", validade.Format("2006-01-02")})
	}
	return out
}

func rotuloAmbiente(a string) string {
	if a == "sandbox" {
		return "Teste (sandbox)"
	}
	return "Produção"
}

// ---- Atividade ----

// IntegPaginaEventos é a atividade paginada.
type IntegPaginaEventos struct {
	Items   []IntegEvento `json:"items"`
	Total   int           `json:"total"`
	Page    int           `json:"page"`
	PerPage int           `json:"per_page"`
}

func (s *Service) atividade(ctx context.Context, tx pgx.Tx, m metadado, j db.Janela) ([]IntegEvento, int, error) {
	out := []IntegEvento{}
	var total int
	var q, qc string
	var args []any
	lojas, restrito, err := perms.Restrito(ctx, tx) // o log de uma conexão só sai para quem tem a loja dela
	if err != nil {
		return nil, 0, err
	}
	switch m.Fonte {
	case FonteGenerica:
		onde := ` FROM integracoes_eventos e WHERE e.provedor = $1 AND (NOT $2::boolean OR e.conexao_id IS NULL
			OR EXISTS (SELECT 1 FROM integracoes_conexoes c WHERE c.id = e.conexao_id AND (c.loja_id IS NULL OR c.loja_id = ANY($3))))`
		qc = `SELECT count(*)` + onde
		q = `SELECT e.em, e.tipo, e.resultado, e.resumo, e.ref` + onde + ` ORDER BY e.em DESC, e.id DESC`
		args = []any{m.ID, restrito, lojas}
	case FonteCanais:
		// só a atividade de quem já vê os canais (o log é do módulo de origem)
		if !perms.Has(ctx, m.PermVerOrigem) {
			return out, 0, nil
		}
		onde := ` FROM mkt_log l JOIN mkt_contas c ON c.id = l.conta_id WHERE c.canal = $1 AND (NOT $2::boolean OR c.loja_id = ANY($3))`
		qc = `SELECT count(*)` + onde
		q = `SELECT l.em, l.tipo, CASE l.nivel WHEN 'erro' THEN 'falhou' WHEN 'aviso' THEN 'aviso' ELSE 'ok' END, l.mensagem, ''` + onde + ` ORDER BY l.em DESC, l.id DESC`
		args = []any{m.ProvedorCanal, restrito, lojas}
	case FonteAutomacao:
		// as entregas dos webhooks desta plataforma, inclusive os exemplos enviados pelo botão «Enviar exemplo»
		if ver, err := s.detalharOrigem(ctx, tx, m); err != nil || !ver {
			return out, 0, err
		}
		qc = `SELECT count(*) FROM webhook_entregas d JOIN webhooks w ON w.id = d.webhook_id WHERE w.origem = $1`
		q = `SELECT d.criado_em, d.evento_tipo, CASE d.estado WHEN 'entregue' THEN 'ok' WHEN 'falhou' THEN 'falhou' ELSE 'aviso' END, w.nome, ''
			FROM webhook_entregas d JOIN webhooks w ON w.id = d.webhook_id WHERE w.origem = $1 ORDER BY d.criado_em DESC, d.id DESC`
		args = []any{m.ID}
	default:
		return out, 0, nil
	}
	if err := tx.QueryRow(ctx, qc, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limite, argsJ := j.SQLParam(len(args) + 1)
	rows, err := tx.Query(ctx, q+limite, append(args, argsJ...)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var e IntegEvento
		if err := rows.Scan(&e.Em, &e.Tipo, &e.Resultado, &e.Resumo, &e.Ref); err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// Atividade lista, da mais nova para a mais antiga, o que aconteceu na integração. Exige integracoes.ver.
func (s *Service) Atividade(ctx context.Context, id string, page, perPage int) (IntegPaginaEventos, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return IntegPaginaEventos{}, err
	}
	m, ok := metadadoDe(id)
	if !ok {
		return IntegPaginaEventos{}, apperr.NotFound("Integração")
	}
	j := db.NovaJanela(page, min(max(perPage, 1), 200), 1, 0)
	out := IntegPaginaEventos{Page: j.Page, PerPage: j.Per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out.Items, out.Total, err = s.atividade(ctx, tx, m, j)
		return err
	})
	return out, err
}

// ---- Conectar ----

// IntegIniciarOut diz o que fazer para conectar: abrir a tela do módulo que já existe, autorizar no site do provedor, ou
// preencher as chaves.
type IntegIniciarOut struct {
	Tipo   string  `json:"tipo" enum:"existente,oauth,chaves" doc:"existente: a conexão se faz na tela do módulo de origem"`
	Rota   string  `json:"rota,omitempty" doc:"existente: caminho da tela dentro do app"`
	Rotulo string  `json:"rotulo,omitempty"`
	URL    string  `json:"url,omitempty" doc:"oauth: endereço onde a pessoa autoriza"`
	Campos []Campo `json:"campos,omitempty" doc:"chaves: campos do formulário"`
	Nonce  string  `json:"-"`
}

func (s *Service) exigirConfigurar(ctx context.Context, m metadado) error {
	if m.Pessoal && !perms.Has(ctx, PermConfigurar) {
		// conexão da própria pessoa (CON-08): basta ser uma pessoa logada (chave de API e contador não têm conta Google); o dono é
		// conferido em conexaoGenerica
		p, err := perms.PrincipalUsuario(ctx)
		if err == nil && p.Tipo != "usuario" {
			err = apperr.Forbidden("Somente um usuário conectado no sistema vincula a própria conta.")
		}
		return err
	}
	if err := perms.Require(ctx, PermConfigurar); err != nil {
		return err
	}
	if m.PermOrigem != "" {
		return perms.Require(ctx, m.PermOrigem)
	}
	return nil
}

var errSemConector = "A conexão com este serviço ainda está sendo preparada. Use «Sugerir integração» ou «Avisar-me» para saber quando estiver disponível."

// Iniciar começa a conexão. Exige integracoes.configurar e, quando a integração tem tela própria, a permissão dela.
func (s *Service) Iniciar(ctx context.Context, id, ambiente, apelido string) (IntegIniciarOut, error) {
	m, ok := metadadoDe(id)
	if !ok {
		return IntegIniciarOut{}, apperr.NotFound("Integração")
	}
	if err := s.exigirConfigurar(ctx, m); err != nil {
		return IntegIniciarOut{}, err
	}
	if m.Fonte == FonteCanais || m.Fonte == FonteBancos || m.Fonte == FonteArquivo || m.Fonte == FonteAutomacao {
		return IntegIniciarOut{Tipo: "existente", Rota: m.RotaConfig, Rotulo: m.RotuloConfig}, nil
	}
	c := s.conector(id)
	if m.Fonte != FonteGenerica || c == nil {
		return IntegIniciarOut{}, apperr.Conflict(errSemConector)
	}
	if ambiente != "sandbox" {
		ambiente = "producao"
	}
	if oc, ok := c.(ConectorOAuth); ok && !oc.OAuthDisponivel() && len(c.Campos()) == 0 {
		return IntegIniciarOut{}, apperr.Conflict("Aguardando credenciais: o aplicativo do Nitrous neste serviço ainda não foi registrado no servidor.")
	}
	if oc := s.oauthDe(id); oc != nil {
		return s.iniciarOAuth(ctx, id, oc, ambiente, strings.TrimSpace(apelido))
	}
	url, err := c.Iniciar(ctx, IniciarEntrada{Ambiente: ambiente, Apelido: strings.TrimSpace(apelido)})
	if errors.Is(err, ErrSemOAuth) {
		if len(c.Campos()) == 0 {
			return IntegIniciarOut{}, apperr.Conflict(errSemConector)
		}
		return IntegIniciarOut{Tipo: "chaves", Campos: c.Campos()}, nil
	}
	if err != nil {
		return IntegIniciarOut{}, apperr.InvalidMsg(err.Error())
	}
	return IntegIniciarOut{Tipo: "oauth", URL: url}, nil
}

// IntegChavesIn é a conexão por chaves.
type IntegChavesIn struct {
	Apelido  string            `json:"apelido,omitempty" maxLength:"60"`
	Ambiente string            `json:"ambiente,omitempty" enum:"producao,sandbox"`
	Campos   map[string]string `json:"campos" doc:"Valor de cada campo do formulário do conector"`
}

func (s *Service) validarCampos(c Conector, in map[string]string) (Credenciais, error) {
	cred := Credenciais{}
	f := apperr.Fields{}
	conhecidos := map[string]bool{}
	for _, cp := range c.Campos() {
		conhecidos[cp.Nome] = true
		v := strings.TrimSpace(in[cp.Nome])
		if v == "" && cp.Obrigatorio {
			f.Add("campos."+cp.Nome, "Informe "+strings.ToLower(cp.Rotulo)+".")
		}
		if len(v) > 4000 {
			f.Add("campos."+cp.Nome, "Valor grande demais.")
		}
		if v != "" {
			cred[cp.Nome] = v
		}
	}
	for k := range in {
		if !conhecidos[k] {
			f.Add("campos."+k, "Campo desconhecido.")
		}
	}
	return cred, f.Err()
}

// ConectarChaves confere as chaves no provedor e, se valerem, guarda a conexão com as credenciais cifradas. Exige
// integracoes.configurar.
func (s *Service) ConectarChaves(ctx context.Context, id string, in IntegChavesIn) (IntegConexao, error) {
	m, ok := metadadoDe(id)
	if !ok {
		return IntegConexao{}, apperr.NotFound("Integração")
	}
	if err := s.exigirConfigurar(ctx, m); err != nil {
		return IntegConexao{}, err
	}
	c := s.conector(id)
	if m.Fonte != FonteGenerica || c == nil || len(c.Campos()) == 0 {
		return IntegConexao{}, apperr.Conflict(errSemConector)
	}
	cred, err := s.validarCampos(c, in.Campos)
	if err != nil {
		return IntegConexao{}, err
	}
	if s.cofre == nil {
		return IntegConexao{}, apperr.Conflict("A chave de criptografia do servidor não está configurada: não é possível armazenar credenciais.")
	}
	ambiente := in.Ambiente
	if ambiente != "sandbox" {
		ambiente = "producao"
	}
	t, err := c.Testar(ctx, cred, ambiente)
	if err != nil {
		return IntegConexao{}, apperr.InvalidMsg("O serviço recusou as chaves: " + err.Error())
	}
	apelido := strings.TrimSpace(in.Apelido)
	if apelido == "" {
		apelido = t.Apelido
	}
	if apelido == "" {
		apelido = m.Nome
	}
	p := authctx.Atual(ctx)
	conexao := uuid.Must(uuid.NewV7())
	var out IntegConexao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO integracoes_conexoes (id, provedor, apelido, ext_conta_id, ambiente, estado, escopos, created_by)
			VALUES ($1, $2, $3, $4, $5, 'conectada', $6, $7)`, conexao, id, apelido, t.ExtContaID, ambiente, nzs(t.Escopos), p.AtorID()); err != nil {
			return db.UnicaEmConflito(err, mensagemContaJaConectada(id), "integracoes_conexoes_ext_uq", "integracoes_conexoes_whatsapp_oficial_uq")
		}
		if err := s.guardar(ctx, tx, p.TenantID, conexao, cred); err != nil {
			return err
		}
		if err := s.evento(ctx, tx, &conexao, id, "conectada", "ok", "Conexão feita por chaves ("+rotuloAmbiente(ambiente)+")"); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, ConexaoAuditoria, conexao, "conectar", map[string]any{"provedor": id, "ambiente": ambiente}); err != nil {
			return err
		}
		out = IntegConexao{ID: conexao, Apelido: apelido, Estado: "conectada", Ambiente: ambiente, GerenciavelAqui: true}
		return nil
	})
	return out, err
}

func nzs(x []string) []string {
	if x == nil {
		return []string{}
	}
	return x
}

func (s *Service) guardar(ctx context.Context, tx pgx.Tx, tenant, conexao uuid.UUID, cred Credenciais) error {
	for campo, valor := range cred {
		cif, err := s.cofre.selar(tenant.String(), conexao.String(), campo, valor)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO integracoes_credenciais (conexao_id, campo, cifrado, ultimos4) VALUES ($1, $2, $3, $4)
			ON CONFLICT (conexao_id, campo) DO UPDATE SET cifrado = EXCLUDED.cifrado, ultimos4 = EXCLUDED.ultimos4, versao = integracoes_credenciais.versao + 1, updated_at = now()`,
			conexao, campo, cif, ultimos4(valor)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) evento(ctx context.Context, tx pgx.Tx, conexao *uuid.UUID, provedor, tipo, resultado, resumo string) error {
	_, err := tx.Exec(ctx, `INSERT INTO integracoes_eventos (conexao_id, provedor, tipo, resultado, resumo) VALUES ($1, $2, $3, $4, $5)`, conexao, provedor, tipo, resultado, resumo)
	return err
}

// conexaoGenerica carrega a conexão (404 para a de outra empresa) e confere a loja e a permissão.
func (s *Service) conexaoGenerica(ctx context.Context, tx pgx.Tx, id uuid.UUID, travar bool) (provedor, estado, ambiente string, err error) {
	q := `SELECT provedor, estado, ambiente, loja_id FROM integracoes_conexoes WHERE id = $1`
	if travar {
		q += ` FOR UPDATE`
	}
	var loja *uuid.UUID
	if err = tx.QueryRow(ctx, q, id).Scan(&provedor, &estado, &ambiente, &loja); errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", apperr.NotFound("Conexão")
	}
	if err != nil {
		return
	}
	if err = perms.RequireLojaOpcional(ctx, tx, loja); err != nil {
		return "", "", "", err
	}
	m, _ := metadadoDe(provedor)
	if err = s.exigirConfigurar(ctx, m); err != nil || !m.Pessoal || perms.Has(ctx, PermConfigurar) {
		return provedor, estado, ambiente, err
	}
	// conexão pessoal: só quem a criou mexe nela (quem administra integrações também)
	var dono *uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT created_by FROM integracoes_conexoes WHERE id = $1`, id).Scan(&dono); err != nil {
		return
	}
	if dono == nil || *dono != authctx.Atual(ctx).AtorID() {
		return "", "", "", apperr.NotFound("Conexão")
	}
	return
}

const (
	msgOutraConta = "Estas chaves são de outra conta: para conectar outra conta, use «Desconectar» e conecte a outra."
	// avisoContaNaoConferida vai na resposta quando não há como comparar a conta das chaves novas com a da conexão.
	avisoContaNaoConferida = "Não foi possível verificar se estas chaves são da mesma conta anterior: confira no serviço."
)

// NovasChaves troca as credenciais de uma conexão pelas da mesma conta (depois de conferi-las no provedor). Outra conta é recusada:
// cobranças na maquininha, avisos e configurações por conta ficariam presos à antiga; para isso há o desconectar, que confere o que
// está pendente. Exige integracoes.configurar.
func (s *Service) NovasChaves(ctx context.Context, id uuid.UUID, campos map[string]string) (IntegConexao, error) {
	var provedor, ambiente string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var estado string
		var err error
		provedor, estado, ambiente, err = s.conexaoGenerica(ctx, tx, id, false)
		if err == nil && estado == "desconectada" {
			err = apperr.Conflict("Esta conexão foi desconectada. Conecte novamente.")
		}
		return err
	}); err != nil {
		return IntegConexao{}, err
	}
	c := s.conector(provedor)
	if c == nil {
		return IntegConexao{}, apperr.Conflict(errSemConector)
	}
	cred, err := s.validarCampos(c, campos)
	if err != nil {
		return IntegConexao{}, err
	}
	if s.cofre == nil {
		return IntegConexao{}, apperr.Conflict("A chave de criptografia do servidor não está configurada: não é possível armazenar credenciais.")
	}
	p := authctx.Atual(ctx)
	// o opcional deixado em branco continua o guardado: o teste vale para o conjunto que vai ficar, não só para o que foi digitado
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		guardadas, err := s.abrirCredenciais(ctx, tx, p.TenantID, id)
		if errors.Is(err, errCredencialIlegivel) {
			return nil // trocar as chaves é justamente o conserto de uma credencial que não abre mais
		}
		for _, cp := range c.Campos() {
			if v := guardadas[cp.Nome]; !cp.Obrigatorio && cred[cp.Nome] == "" && v != "" {
				cred[cp.Nome] = v
			}
		}
		return err
	}); err != nil {
		return IntegConexao{}, err
	}
	t, err := c.Testar(ctx, cred, ambiente)
	if err != nil {
		return IntegConexao{}, apperr.InvalidMsg("O serviço recusou as chaves: " + err.Error())
	}
	var out IntegConexao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, estado, _, err := s.conexaoGenerica(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if estado == "desconectada" {
			return apperr.Conflict("Esta conexão foi desconectada. Conecte novamente.")
		}
		var conta string
		if err := tx.QueryRow(ctx, `SELECT ext_conta_id FROM integracoes_conexoes WHERE id = $1`, id).Scan(&conta); err != nil {
			return err
		}
		conferida := conta != "" && t.ExtContaID != ""
		if conferida && t.ExtContaID != conta {
			return apperr.Conflict(msgOutraConta)
		}
		if !conferida {
			// sem como saber se é a mesma conta: o dono do provedor confere o que não pode ficar para trás (cobrança sem resultado)
			s.mu.RLock()
			gancho := s.aoTrocarSem[provedor]
			s.mu.RUnlock()
			if gancho != nil {
				if err := gancho(ctx, tx, id); err != nil {
					return err
				}
			}
		}
		if err := s.guardar(ctx, tx, p.TenantID, id, cred); err != nil {
			return err
		}
		// a conexão que era por autorização (OAuth) passa a valer só pelas chaves: sem o token antigo, que a renovação poria por cima
		if _, err := tx.Exec(ctx, `DELETE FROM integracoes_credenciais WHERE conexao_id = $1 AND campo = 'refresh_token'`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE integracoes_credenciais SET expira_em = NULL WHERE conexao_id = $1 AND campo = 'access_token'`, id); err != nil {
			return err
		}
		// conexão que ainda não tinha a conta gravada passa a ter; outra conexão da empresa com a mesma conta recusa a troca
		if _, err := tx.Exec(ctx, `UPDATE integracoes_conexoes SET estado = 'conectada', erro_codigo = '', erro_msg = '', ext_conta_id = COALESCE(NULLIF($2, ''), ext_conta_id), updated_at = now(), saude_em = clock_timestamp() WHERE id = $1`, id, t.ExtContaID); err != nil {
			return db.UnicaEmConflito(err, mensagemContaJaConectada(provedor), "integracoes_conexoes_ext_uq", "integracoes_conexoes_whatsapp_oficial_uq")
		}
		if err := s.evento(ctx, tx, &id, provedor, "credencial_trocada", "ok", "Credenciais trocadas"); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, ConexaoAuditoria, id, "trocar_credencial", map[string]any{"provedor": provedor}); err != nil {
			return err
		}
		out, err = s.ler(ctx, tx, id)
		if !conferida {
			out.Atencao = avisoContaNaoConferida
		}
		return err
	})
	return out, err
}

func (s *Service) ler(ctx context.Context, tx pgx.Tx, id uuid.UUID) (IntegConexao, error) {
	var c IntegConexao
	err := tx.QueryRow(ctx, `SELECT id, apelido, estado, ambiente, ultima_sync_em, erro_msg FROM integracoes_conexoes WHERE id = $1`, id).
		Scan(&c.ID, &c.Apelido, &c.Estado, &c.Ambiente, &c.UltimaSync, &c.Erro)
	c.GerenciavelAqui = true
	return c, err
}

var errCredencialIlegivel = apperr.Conflict("Não foi possível abrir as credenciais armazenadas. Informe as chaves novamente.")

// abrirCredenciais decifra o que está guardado na conexão.
func (s *Service) abrirCredenciais(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (Credenciais, error) {
	rows, err := tx.Query(ctx, `SELECT campo, cifrado FROM integracoes_credenciais WHERE conexao_id = $1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cred := Credenciais{}
	for rows.Next() {
		var campo string
		var cif []byte
		if err := rows.Scan(&campo, &cif); err != nil {
			return nil, err
		}
		v, err := s.cofre.abrir(tenant.String(), id.String(), campo, cif)
		if err != nil {
			return nil, errCredencialIlegivel
		}
		cred[campo] = v
	}
	return cred, rows.Err()
}

// Testar confere de novo a credencial no provedor e atualiza o estado da conexão. Exige integracoes.configurar.
func (s *Service) Testar(ctx context.Context, id uuid.UUID) (IntegConexao, error) {
	var provedor, ambiente string
	var cred Credenciais
	p := authctx.Atual(ctx)
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var estado string
		var err error
		if provedor, estado, ambiente, err = s.conexaoGenerica(ctx, tx, id, false); err != nil {
			return err
		}
		if estado == "desconectada" {
			return apperr.Conflict("Esta conexão foi desconectada.")
		}
		cred, err = s.abrirCredenciais(ctx, tx, p.TenantID, id)
		return err
	}); err != nil {
		return IntegConexao{}, err
	}
	c := s.conector(provedor)
	if c == nil {
		return IntegConexao{}, apperr.Conflict(errSemConector)
	}
	if _, ok := c.(ConectorOAuth); ok && cred["refresh_token"] != "" {
		// o acesso pode ter vencido: renova antes de testar (e dá a conexão como «reconectar» se o provedor recusar)
		if t, err := s.Token(ctx, id); err == nil {
			cred = t.Credenciais
		} else if errors.Is(err, ErrReconectar) {
			return IntegConexao{}, apperr.Conflict("A autorização venceu: conecte a conta novamente.")
		}
	}
	_, terr := c.Testar(ctx, cred, ambiente)
	var out IntegConexao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, _, _, err := s.conexaoGenerica(ctx, tx, id, true); err != nil {
			return err
		}
		if terr != nil {
			if _, err := tx.Exec(ctx, `UPDATE integracoes_conexoes SET estado = 'erro', erro_codigo = 'teste', erro_msg = $2, updated_at = now(), saude_em = clock_timestamp() WHERE id = $1`, id, terr.Error()); err != nil {
				return err
			}
			if err := s.evento(ctx, tx, &id, provedor, "teste", "falhou", terr.Error()); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE integracoes_conexoes SET estado = 'conectada', erro_codigo = '', erro_msg = '', ultima_sync_em = now(), updated_at = now(), saude_em = clock_timestamp() WHERE id = $1`, id); err != nil {
				return err
			}
			if err := s.evento(ctx, tx, &id, provedor, "teste", "ok", "Teste de conexão feito"); err != nil {
				return err
			}
		}
		// entidade própria: o histórico da conexão guarda só o que muda o acesso (conectar, trocar, desconectar).
		// Só o resultado: a mensagem do provedor fica na atividade da integração.
		resultado := "ok"
		if terr != nil {
			resultado = "falhou"
		}
		if err := audit.Log(ctx, tx, "integracao_teste", id, "testada", map[string]any{"provedor": provedor, "resultado": resultado}); err != nil {
			return err
		}
		var err error
		out, err = s.ler(ctx, tx, id)
		return err
	})
	return out, err
}

// Desconectar apaga as credenciais e marca a conexão como desconectada (idempotente). Exige integracoes.configurar.
func (s *Service) Desconectar(ctx context.Context, id uuid.UUID) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		provedor, estado, _, err := s.conexaoGenerica(ctx, tx, id, true)
		if err != nil || estado == "desconectada" {
			return err
		}
		s.mu.RLock()
		gancho := s.aoDesligar[provedor]
		s.mu.RUnlock()
		if gancho != nil {
			if err := gancho(ctx, tx, id, estado); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM integracoes_credenciais WHERE conexao_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE integracoes_conexoes SET estado = 'desconectada', updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := s.evento(ctx, tx, &id, provedor, "desconectada", "ok", "Conexão desconectada; credenciais excluídas"); err != nil {
			return err
		}
		return audit.Log(ctx, tx, ConexaoAuditoria, id, "desconectar", map[string]any{"provedor": provedor})
	})
}

// ---- Sugestões ----

// IntegSugestaoIn é «Sugerir integração» (ou «Avisar-me», com tipo interesse).
type IntegSugestaoIn struct {
	Nome         string `json:"nome" minLength:"2" maxLength:"80" doc:"Nome da integração desejada"`
	ParaQue      string `json:"para_que,omitempty" maxLength:"600" doc:"Para que a empresa usaria"`
	Importancia  string `json:"importancia,omitempty" enum:"baixa,media,alta"`
	EmailRetorno string `json:"email_retorno,omitempty" maxLength:"120" doc:"Opcional: para o time avisar quando houver novidade"`
	Tipo         string `json:"tipo,omitempty" enum:"sugestao,interesse" doc:"interesse: «Avisar-me» de uma integração em breve (não gera aviso no sino)"`
}

type IntegSugestaoOut struct {
	ID uuid.UUID `json:"id"`
}

// Sugerir grava a sugestão da empresa e avisa no sino de quem administra o produto (sem e-mail automático). Qualquer pessoa
// autenticada pode; no máximo 10 por dia por pessoa.
func (s *Service) Sugerir(ctx context.Context, in IntegSugestaoIn) (IntegSugestaoOut, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return IntegSugestaoOut{}, err
	}
	f := apperr.Fields{}
	nome := strings.TrimSpace(in.Nome)
	if len([]rune(nome)) < 2 {
		f.Add("nome", "Informe o nome da integração.")
	}
	email := strings.TrimSpace(in.EmailRetorno)
	if email != "" && !texto.EmailValido(email) {
		f.Add("email_retorno", "E-mail inválido.")
	}
	if err := f.Err(); err != nil {
		return IntegSugestaoOut{}, err
	}
	imp, tipo := in.Importancia, in.Tipo
	if imp != "baixa" && imp != "alta" {
		imp = "media"
	}
	if tipo != "interesse" {
		tipo = "sugestao"
	}
	id := uuid.Must(uuid.NewV7())
	var usuario uuid.UUID
	if p.Tipo == "usuario" {
		usuario = p.UserID
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM integracoes_sugestoes WHERE user_id IS NOT DISTINCT FROM $1 AND criado_em > now() - interval '24 hours'`,
			num.UUIDOuNil(usuario)).Scan(&n); err != nil {
			return err
		}
		if n >= limiteSugestoesDia {
			return apperr.TooManyRequests("Você já enviou várias sugestões hoje. Tente novamente amanhã.", time.Hour)
		}
		_, err := tx.Exec(ctx, `INSERT INTO integracoes_sugestoes (id, user_id, tipo, nome, para_que, importancia, email_retorno) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			id, num.UUIDOuNil(usuario), tipo, nome, strings.TrimSpace(in.ParaQue), imp, email)
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "integracao_sugestao", id, "enviada", map[string]any{"tipo": tipo})
	})
	if err != nil {
		return IntegSugestaoOut{}, err
	}
	if admins := s.listaAdmins(); tipo == "sugestao" && len(admins) > 0 {
		titulo := "Sugestão de integração: " + nome
		texto := strings.TrimSpace(in.ParaQue)
		if texto == "" {
			texto = "Enviada por " + p.Nome + "."
		}
		// Falha ao avisar não derruba a sugestão (ela já está gravada e a lista do administrador a mostra).
		if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
			var n int
			return tx.QueryRow(ctx, `SELECT app_integracoes_avisar_admin($1, $2, $3, $4)`, admins, id, titulo, texto).Scan(&n)
		}); err != nil {
			slog.ErrorContext(ctx, "integracoes: aviso de sugestão ao administrador do produto", "err", err)
		}
	}
	return IntegSugestaoOut{ID: id}, nil
}

// ehAdminProduto: a pessoa está na lista NITROUS_ADMIN_PRODUTO_EMAILS. Só sessão de pessoa (nunca chave de API) e nunca por ser
// administradora da própria empresa.
func (s *Service) ehAdminProduto(ctx context.Context, tx pgx.Tx) (bool, error) {
	p, ok := authctx.From(ctx)
	if !ok || p.Tipo != "usuario" || p.UserID == uuid.Nil {
		return false, nil
	}
	s.mu.RLock()
	vazia := len(s.admins) == 0
	s.mu.RUnlock()
	if vazia {
		return false, nil
	}
	var email string
	if err := tx.QueryRow(ctx, `SELECT lower(email) FROM users WHERE id = $1`, p.UserID).Scan(&email); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.admins[email], nil
}

// IntegSugestao é uma sugestão recebida, vista só por quem administra o produto.
type IntegSugestao struct {
	ID           uuid.UUID `json:"id"`
	Empresa      string    `json:"empresa"`
	Tipo         string    `json:"tipo" enum:"sugestao,interesse"`
	Nome         string    `json:"nome"`
	ParaQue      string    `json:"para_que"`
	Importancia  string    `json:"importancia"`
	EmailRetorno string    `json:"email_retorno,omitempty"`
	Usuario      string    `json:"usuario,omitempty"`
	CriadoEm     time.Time `json:"criado_em"`
}

// ListarSugestoes devolve as sugestões de todas as empresas, só para quem está na lista de administradores do produto.
func (s *Service) ListarSugestoes(ctx context.Context) ([]IntegSugestao, error) {
	var admin bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		admin, err = s.ehAdminProduto(ctx, tx)
		return err
	}); err != nil {
		return nil, err
	}
	if !admin {
		return nil, apperr.SemPermissao()
	}
	out := []IntegSugestao{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT o_id, o_empresa, o_tipo, o_nome, o_para_que, o_importancia, o_email_retorno, o_usuario, o_criado_em FROM app_integracoes_sugestoes_admin(200)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x IntegSugestao
			if err := rows.Scan(&x.ID, &x.Empresa, &x.Tipo, &x.Nome, &x.ParaQue, &x.Importancia, &x.EmailRetorno, &x.Usuario, &x.CriadoEm); err != nil {
				return err
			}
			out = append(out, x)
		}
		return rows.Err()
	})
	return out, err
}

// Configurar guarda a configuração de uma conexão (ConectorConfig: ex.: serviços dos Correios). O conector confere e normaliza;
// a configuração nunca leva credencial. Exige integracoes.configurar.
func (s *Service) Configurar(ctx context.Context, id uuid.UUID, in map[string]any) (IntegConexao, error) {
	var out IntegConexao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// leitura (com trava), validação e gravação na mesma transação: a conexão não muda no meio
		provedor, estado, _, err := s.conexaoGenerica(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if estado == "desconectada" {
			return apperr.Conflict("Esta conexão foi desconectada. Conecte novamente.")
		}
		cc, ok := s.conector(provedor).(ConectorConfig)
		if !ok {
			return apperr.Conflict("Esta integração não tem configuração por conexão.")
		}
		cfg, err := cc.ValidarConfig(in)
		if err != nil {
			return apperr.InvalidMsg(err.Error())
		}
		if err := salvarConfigTx(ctx, tx, id, cfg); err != nil {
			return err
		}
		if err := s.evento(ctx, tx, &id, provedor, "configurada", "ok", "Configuração da conexão salva"); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, ConexaoAuditoria, id, "configurar", map[string]any{"provedor": provedor}); err != nil {
			return err
		}
		out, err = s.ler(ctx, tx, id)
		out.Config = cfg
		return err
	})
	return out, err
}

// mensagemContaJaConectada: o número do WhatsApp oficial é o que o webhook usa para achar a empresa, então a recusa não confirma que ele
// já existe em outra empresa; os demais provedores mantêm o texto de sempre.
func mensagemContaJaConectada(provedor string) string {
	if provedor == "whatsapp_oficial" {
		return "Não foi possível conectar esta conta. Confira os dados ou fale com o suporte."
	}
	return "Esta conta já está conectada."
}
