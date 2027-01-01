// Package canais é o service dos Canais de venda (Mercado Livre, Shopee…): contas conectadas por OAuth, credenciais cifradas
// com renovação serializada, receptor de avisos, fila de trabalho com limitador global por canal e o gancho do estoque. A tela
// (CV-06), a API HTTP e o MCP chamam este mesmo service. Plano: docs/modulos/canais-venda.md.
//
// O pacote não conhece nenhum canal: fala só com conector.Conector. O que é de um canal (URLs, assinaturas, nomes de campo)
// fica no pacote conector do canal.
package canais

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/platform/travas"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
)

const (
	PermVer              = "canais.ver"
	PermConfigurar       = "canais.configurar"
	PermSincronizar      = "canais.sincronizar"
	SituacaoConectada    = "conectada"
	SituacaoReconectar   = "reconectar"
	SituacaoDesconectada = "desconectada"

	// Tipos de job.
	JobSync    = "sync"    // consulta de reserva: pedidos novos desde o marco (e, se pedido, os anúncios)
	JobEstoque = "estoque" // empurra o saldo atual de um anúncio (ou variação) ao canal
	JobPreco   = "preco"   // empurra um preço
	JobPedido  = "pedido"  // busca de novo um pedido que o canal avisou
	JobAnuncio = "anuncio" // busca de novo um anúncio que o canal avisou
)

// Config ajusta o service; os zeros viram os padrões de Padrao.
type Config struct {
	RetornoBase     string // endereço público da API (o canal volta para <base>/v1/canais/retorno/<canal>)
	AppURL          string // para onde o retorno do OAuth devolve o navegador
	LoteJobs        int    // jobs reservados por empresa a cada rodada
	LoteAvisos      int    // avisos reservados por empresa a cada rodada
	MaxTentativas   int    // tentativas até o job ficar «falhou»
	Espera          func(n int) time.Duration
	Reserva         time.Duration // quanto uma reserva dura antes de outro trabalhador retomar
	MargemRenovacao time.Duration // renova o token quando falta menos que isto
	JanelaEstoque   time.Duration // espera antes de enviar o estoque (junta várias mudanças do mesmo anúncio)
	Intervalo       time.Duration // espera entre rodadas sem trabalho
	Paralelo        int           // empresas atendidas ao mesmo tempo
	RetencaoDias    int           // avisos e jobs concluídos são apagados depois disto
	LimiteChamada   time.Duration // tempo máximo de uma chamada ao canal
	AvisosPorMin    int           // avisos aceitos por minuto de cada conta do canal (o excesso leva 429; o canal repete depois)
	MaxAvisosFila   int           // avisos pendentes por conta; passando disto o receptor descarta o novo (e registra)
	EsperaNota      time.Duration // quanto o envio da NF-e ao canal espera a nota ser autorizada antes de olhar de novo (CV-05)
}

func (c Config) comPadroes() Config {
	if c.EsperaNota <= 0 {
		c.EsperaNota = 20 * time.Second
	}
	if c.LoteJobs <= 0 {
		c.LoteJobs = 20
	}
	if c.LoteAvisos <= 0 {
		c.LoteAvisos = 50
	}
	if c.MaxTentativas <= 0 {
		c.MaxTentativas = 8
	}
	if c.Espera == nil {
		c.Espera = EsperaCrescente
	}
	if c.Reserva <= 0 {
		c.Reserva = 5 * time.Minute
	}
	if c.MargemRenovacao <= 0 {
		c.MargemRenovacao = 10 * time.Minute
	}
	if c.JanelaEstoque < 0 {
		c.JanelaEstoque = 0
	}
	if c.Intervalo <= 0 {
		c.Intervalo = 2 * time.Second
	}
	if c.Paralelo <= 0 {
		c.Paralelo = 4
	}
	if c.RetencaoDias <= 0 {
		c.RetencaoDias = 30
	}
	if c.AvisosPorMin <= 0 {
		c.AvisosPorMin = 600
	}
	if c.MaxAvisosFila <= 0 {
		c.MaxAvisosFila = 500
	}
	if c.LimiteChamada <= 0 {
		c.LimiteChamada = 30 * time.Second
	}
	return c
}

// EsperaCrescente: 30s, 1min, 2min… dobrando até 6 horas, com 20% de variação para as tentativas de várias contas não
// baterem juntas no canal.
func EsperaCrescente(n int) time.Duration {
	d := 30 * time.Second
	for i := 1; i < n && d < 6*time.Hour; i++ {
		d *= 2
	}
	d = min(d, 6*time.Hour)
	return d + time.Duration(float64(d)*0.2*rand.Float64())
}

// Service é o service dos canais.
type Service struct {
	db    *db.DB
	cofre *Cofre
	reg   *conector.Registro
	lim   *Limitador
	// avisosLim limita os avisos por conta do canal. Fica na memória DESTE processo (platform/limite): vale porque a produção
	// roda uma instância só (docs/PRODUCAO.md); com N instâncias o limite efetivo é N vezes maior. O teto de avisos pendentes
	// por conta (MaxAvisosFila) é no banco e vale para qualquer número de instâncias.
	avisosLim *limite.Limitador
	cfg       Config
	agora     func() time.Time

	travaEtiquetas travas.PorChave // CV-10: fila em memória das chamadas iguais de etiquetas (antes da trava advisory do banco)

	// AoPedido recebe cada pedido que o canal informa (consulta de reserva, aviso). A CV-05 liga aqui a criação do pedido de
	// venda; sem ela (CV-01) o pedido só aparece na atividade. Precisa ser idempotente (o mesmo pedido chega várias vezes).
	AoPedido func(ctx context.Context, tx pgx.Tx, conta ContaRef, p conector.PedidoCanal) error

	arquivos storage.Storage // CV-08: de onde saem as fotos dos produtos; nil = publicar anúncio não envia fotos

	parc *Parceiros          // CV-05: os services que criam a venda; nil = o pedido só aparece na atividade
	fin  *financeiro.Service // CV-11: conciliação dos repasses; nil = o repasse só é listado
}

// ContaRef identifica a conta e a loja para quem trata um pedido ou anúncio.
type ContaRef struct {
	ID, LojaID uuid.UUID
	Canal      string
}

// New monta o service. cofre guarda as credenciais; o registro recebe os conectores (Registrar).
func New(d *db.DB, cofre *Cofre, cfg Config) *Service {
	return &Service{db: d, cofre: cofre, reg: conector.NovoRegistro(), lim: NovoLimitador(), cfg: cfg.comPadroes(), agora: time.Now, avisosLim: limite.NovoLimitador(cfg.comPadroes().AvisosPorMin, time.Minute)}
}

// Registrar liga um conector (e a cota dele ao limitador global).
func (s *Service) Registrar(c conector.Conector) {
	s.reg.Registrar(c)
	s.lim.Configurar(c.Canal(), c.Limite())
}

// Conectores devolve o registro (os testes e a CV-03/CV-07 usam).
func (s *Service) Conectores() *conector.Registro { return s.reg }

// Limitador expõe o limitador global (testes e observabilidade).
func (s *Service) Limitador() *Limitador { return s.lim }

// DefinirRelogio troca o relógio do service (só os testes).
func (s *Service) DefinirRelogio(f func() time.Time) { s.agora = f }

func (s *Service) retorno(canal string) string {
	return strings.TrimRight(s.cfg.RetornoBase, "/") + "/v1/canais/retorno/" + canal
}

// sistema é o contexto de quem trabalha em nome da empresa, sem usuário (trabalhadores, consumidor, retorno do OAuth).
func sistema(ctx context.Context, tenant uuid.UUID) context.Context {
	return authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Canais de venda", Tipo: "sistema", Canal: "agendador"})
}

// ---------- contas ----------

// Conta é a conta conectada como a API a mostra. Nunca traz token.
type ContaCanal struct {
	ID            uuid.UUID  `json:"id"`
	Canal         string     `json:"canal"`
	Apelido       string     `json:"apelido"`
	LojaID        uuid.UUID  `json:"loja_id"`
	LojaNome      string     `json:"loja_nome"`
	ExtContaID    string     `json:"ext_conta_id"`
	TipoPessoa    string     `json:"tipo_pessoa"`
	Situacao      string     `json:"situacao" enum:"conectada,reconectar,desconectada"`
	ConectadaEm   time.Time  `json:"conectada_em"`
	UltimaSyncEm  *time.Time `json:"ultima_sync_em,omitempty"`
	ErroCodigo    string     `json:"erro_codigo,omitempty"`
	ErroMsg       string     `json:"erro_msg,omitempty"`
	JobsPendentes int        `json:"jobs_pendentes"`
	JobsFalhos    int        `json:"jobs_falhos"`
}

const selectConta = `SELECT c.id, c.canal, c.apelido, c.loja_id, l.nome, c.ext_conta_id, c.tipo_pessoa, c.situacao, c.conectada_em, c.ultima_sync_em, c.erro_codigo, c.erro_msg,
	(SELECT count(*) FROM mkt_jobs j WHERE j.conta_id = c.id AND j.estado IN ('pendente', 'reservado')),
	(SELECT count(*) FROM mkt_jobs j WHERE j.conta_id = c.id AND j.estado = 'falhou')
	FROM mkt_contas c JOIN lojas l ON l.id = c.loja_id`

func lerConta(r pgx.Row) (ContaCanal, error) {
	var c ContaCanal
	err := r.Scan(&c.ID, &c.Canal, &c.Apelido, &c.LojaID, &c.LojaNome, &c.ExtContaID, &c.TipoPessoa, &c.Situacao, &c.ConectadaEm, &c.UltimaSyncEm, &c.ErroCodigo, &c.ErroMsg, &c.JobsPendentes, &c.JobsFalhos)
	return c, err
}

// ListarContas devolve as contas das lojas a que a pessoa tem acesso (as desconectadas só no histórico).
func (s *Service) ListarContas(ctx context.Context) ([]ContaCanal, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return nil, err
	}
	out := []ContaCanal{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		q, args := selectConta+` WHERE c.situacao <> 'desconectada'`, []any{}
		if restrito {
			q, args = q+` AND c.loja_id = ANY($1)`, []any{lojas}
		}
		rows, err := tx.Query(ctx, q+` ORDER BY c.canal, c.apelido, c.created_at`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := lerConta(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// CanalDisponivel é um canal com conector ligado neste servidor.
type CanalDisponivel struct {
	Canal string `json:"canal"`
	Nome  string `json:"nome"`
}

// CanaisDisponiveis diz quais canais podem ser conectados agora (o aplicativo do Nitrous está configurado no ambiente).
func (s *Service) CanaisDisponiveis(ctx context.Context) ([]CanalDisponivel, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return nil, err
	}
	out := []CanalDisponivel{}
	for _, c := range s.reg.Canais() {
		out = append(out, CanalDisponivel{Canal: c, Nome: nomeDoCanal(c)})
	}
	return out, nil
}

// ObterConta devolve uma conta (404 para a de outra empresa ou de loja sem acesso).
func (s *Service) ObterConta(ctx context.Context, id uuid.UUID) (ContaCanal, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return ContaCanal{}, err
	}
	var c ContaCanal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		c, err = lerConta(tx.QueryRow(ctx, selectConta+` WHERE c.id = $1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Conta")
		}
		if err != nil {
			return err
		}
		return perms.RequireLoja(ctx, tx, c.LojaID)
	})
	return c, err
}

// confereConta exige a conta da empresa, com acesso à loja dela; devolve a conta.
func (s *Service) confereConta(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ContaRef, string, error) {
	var r ContaRef
	var situacao string
	err := tx.QueryRow(ctx, `SELECT id, loja_id, canal, situacao FROM mkt_contas WHERE id = $1 FOR UPDATE`, id).Scan(&r.ID, &r.LojaID, &r.Canal, &situacao)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, "", apperr.NotFound("Conta")
	}
	if err != nil {
		return r, "", err
	}
	return r, situacao, perms.RequireLoja(ctx, tx, r.LojaID)
}

// ---------- conectar (OAuth) ----------

type IniciarConexaoIn struct {
	Canal   string    `json:"canal" minLength:"2" maxLength:"20" doc:"Canal de venda (ml, shopee, magalu, amazon)"`
	LojaID  uuid.UUID `json:"loja_id" doc:"Loja do Nitrous que esta conta atende (uma conta, uma loja)"`
	Apelido string    `json:"apelido,omitempty" maxLength:"80" doc:"Nome para reconhecer a conta; vazio usa o do canal"`
	Dominio string    `json:"dominio,omitempty" maxLength:"120" doc:"Endereço da loja no canal, para os canais que o pedem (Shopify: minha-loja.myshopify.com; Tray: o endereço da loja)"`
}

type IniciarConexaoOut struct {
	URL string `json:"url" doc:"Endereço do canal onde o vendedor autoriza o Nitrous; abra no navegador"`
	// Nonce vai para o navegador de quem iniciou, num cookie HttpOnly (a camada HTTP cuida); nunca aparece no corpo.
	Nonce string `json:"-"`
}

// IniciarConexao grava o estado do OAuth (uso único, vence em 10 minutos) e devolve o endereço de autorização do canal.
func (s *Service) IniciarConexao(ctx context.Context, in IniciarConexaoIn) (IniciarConexaoOut, error) {
	if err := perms.Require(ctx, PermConfigurar); err != nil {
		return IniciarConexaoOut{}, err
	}
	cn, ok := s.reg.Obter(in.Canal)
	if !ok {
		return IniciarConexaoOut{}, apperr.Invalid(map[string]string{"canal": "Canal de venda não disponível."})
	}
	var lojaCanal string
	comLoja, pedeLoja := cn.(conector.AutorizacaoComLoja)
	if pedeLoja {
		var errLoja error
		if lojaCanal, errLoja = comLoja.NormalizarLoja(in.Dominio); errLoja != nil {
			return IniciarConexaoOut{}, apperr.Invalid(map[string]string{"dominio": errLoja.Error()})
		}
	}
	p := authctx.Atual(ctx)
	var envelope string
	nonce, hashNonce, err := novoNonce()
	if err != nil {
		return IniciarConexaoOut{}, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaAlvo(ctx, tx, in.LojaID)
		if err != nil {
			return err
		}
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lojas WHERE id = $1)`, loja).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			return apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
		}
		id := uuid.Must(uuid.NewV7())
		exp := s.agora().Add(10 * time.Minute)
		var user *uuid.UUID
		if u := p.AtorID(); u != uuid.Nil {
			user = &u
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mkt_oauth_estados (id, tenant_id, canal, loja_id, apelido, user_id, nonce_hash, expira_em) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7)`,
			id, in.Canal, loja, strings.TrimSpace(in.Apelido), user, hashNonce, exp); err != nil {
			return err
		}
		if envelope, err = s.cofre.SelarEstado(estado{Tenant: p.TenantID, ID: id, Expira: exp.Unix(), Extra: lojaCanal}); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "canal_conta", id, "conexao_pedida", map[string]any{"canal": in.Canal, "loja_id": loja})
	})
	if err != nil {
		return IniciarConexaoOut{}, err
	}
	if pedeLoja {
		return IniciarConexaoOut{URL: comLoja.URLAutorizacaoComLoja(envelope, s.retorno(in.Canal), lojaCanal), Nonce: nonce}, nil
	}
	return IniciarConexaoOut{URL: cn.URLAutorizacao(envelope, s.retorno(in.Canal)), Nonce: nonce}, nil
}

// NomeCookieNonce é o cookie (HttpOnly, SameSite=Lax) que amarra o retorno do OAuth ao navegador que iniciou a conexão.
const NomeCookieNonce = "nitrous_canais_nonce"

// novoNonce sorteia o nonce do navegador e devolve ele e o hash que fica guardado.
func novoNonce() (nonce string, hash []byte, err error) {
	nonce = token.URL(32)
	return nonce, hashDoNonce(nonce), nil
}

func hashDoNonce(n string) []byte { return token.Hash(n) }

// Retorno é o retorno público do OAuth: o canal devolve o navegador com «code» e «state». O envelope cifrado e de uso único
// prova que a conexão foi iniciada por nós, e o nonce do cookie prova que é o MESMO navegador que a iniciou (sem isso, quem
// obtém um link de autorização poderia fazer a vítima concluir a conexão de outra conta). Devolve se deu certo e a mensagem
// para o vendedor; erros já vêm em português.
func (s *Service) Retorno(ctx context.Context, canal, code, state, nonce, erroCanal string) (ok bool, msg string) {
	return s.RetornoComExtras(ctx, canal, code, state, nonce, erroCanal, nil)
}

// RetornoComExtras é o Retorno para canais cujo retorno traz mais parâmetros (conector.RetornoComExtras; Shopee: shop_id).
func (s *Service) RetornoComExtras(ctx context.Context, canal, code, state, nonce, erroCanal string, extras map[string]string) (ok bool, msg string) {
	fail := func(m string) (bool, string) { return false, m }
	cn, achou := s.reg.Obter(canal)
	if !achou {
		return fail("Canal de venda não disponível.")
	}
	env, err := s.cofre.AbrirEstado(state, s.agora())
	if err != nil {
		return fail("O link de autorização venceu ou já foi usado. Comece a conexão novamente.")
	}
	ctx = sistema(ctx, env.Tenant)
	if env.Extra != "" {
		comEstado := map[string]string{"estado_extra": env.Extra}
		for k, v := range extras {
			if k != "estado_extra" {
				comEstado[k] = v
			}
		}
		extras = comEstado
	}
	var e struct {
		canal, apelido string
		loja           uuid.UUID
		user           *uuid.UUID
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `DELETE FROM mkt_oauth_estados WHERE id = $1 AND expira_em > now() AND nonce_hash = $2 RETURNING canal, loja_id, apelido, user_id`, env.ID, hashDoNonce(nonce)).Scan(&e.canal, &e.loja, &e.apelido, &e.user)
	})
	if err != nil || e.canal != canal {
		return fail("O link de autorização venceu ou já foi usado. Comece a conexão novamente.")
	}
	if erroCanal != "" || code == "" {
		return fail("A autorização foi negada no canal. Tente conectar novamente.")
	}
	cctx, cancel := context.WithTimeout(ctx, s.cfg.LimiteChamada)
	defer cancel()
	var cred conector.Credencial
	var externa conector.ContaExterna
	if rx, usa := cn.(conector.RetornoComExtras); usa {
		cred, externa, err = rx.TrocarCodigoComExtras(cctx, code, s.retorno(canal), extras)
	} else {
		cred, externa, err = cn.TrocarCodigo(cctx, code, s.retorno(canal))
	}
	if err != nil {
		var aut *conector.ErrAutenticacao
		if errors.As(err, &aut) {
			return fail(aut.Msg)
		}
		slog.WarnContext(ctx, "canais: troca do código falhou", "canal_detalhe", canal, "err", err)
		return fail("Não foi possível comunicar com o canal agora. Tente novamente em instantes.")
	}
	if externa.Tipo != "PJ" {
		return fail("No momento, só é possível conectar vendedores pessoa jurídica (CNPJ). Contas de pessoa física emitem outro documento fiscal e ainda não são aceitas.")
	}
	if externa.ID == "" {
		return fail("O canal não identificou a conta do vendedor.")
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return s.gravarConexao(ctx, tx, canal, e.apelido, e.loja, e.user, cred, externa)
	})
	if err != nil {
		if ae, is := apperr.As(err); is {
			return fail(ae.Msg)
		}
		slog.ErrorContext(ctx, "canais: gravar conexão", "canal_detalhe", canal, "err", err)
		return fail("Não foi possível salvar a conexão. Tente novamente.")
	}
	return true, "Conta conectada."
}

var nomesCanal = map[string]string{"ml": "Mercado Livre", "shopee": "Shopee", "nuvemshop": "Nuvemshop", "shopify": "Shopify", "tray": "Tray", "magalu": "Magalu", "amazon": "Amazon"}

func nomeDoCanal(canal string) string {
	if n, ok := nomesCanal[canal]; ok {
		return n
	}
	return "Canal " + canal
}

func (s *Service) gravarConexao(ctx context.Context, tx pgx.Tx, canal, apelido string, loja uuid.UUID, user *uuid.UUID, cred conector.Credencial, ext conector.ContaExterna) error {
	if strings.TrimSpace(apelido) == "" {
		apelido = ext.Apelido
	}
	apelido = strings.TrimSpace(apelido)
	if ext.Escopos == nil { // canal sem escopos (Shopee, às vezes Magalu): a coluna não aceita nulo
		ext.Escopos = []string{}
	}
	var canalVenda uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO canais_venda (id, tenant_id, nome) VALUES ($1, app_tenant(), $2)
		ON CONFLICT (tenant_id, nome) DO UPDATE SET nome = EXCLUDED.nome RETURNING id`, uuid.Must(uuid.NewV7()), nomeDoCanal(canal)).Scan(&canalVenda); err != nil {
		return err
	}
	var id uuid.UUID
	var reconexao bool
	err := tx.QueryRow(ctx, `SELECT id FROM mkt_contas WHERE canal = $1 AND ext_conta_id = $2 FOR UPDATE`, canal, ext.ID).Scan(&id)
	switch {
	case err == nil:
		reconexao = true
		_, err = tx.Exec(ctx, `UPDATE mkt_contas SET apelido = $2, loja_id = $3, canal_venda_id = $4, situacao = 'conectada', escopos = $5, conectada_em = now(),
			erro_codigo = '', erro_msg = '', updated_at = now() WHERE id = $1`, id, apelido, loja, canalVenda, ext.Escopos)
	case errors.Is(err, pgx.ErrNoRows):
		id = uuid.Must(uuid.NewV7())
		_, err = tx.Exec(ctx, `INSERT INTO mkt_contas (id, tenant_id, canal, apelido, loja_id, canal_venda_id, ext_conta_id, tipo_pessoa, escopos) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, 'PJ', $7)`,
			id, canal, apelido, loja, canalVenda, ext.ID, ext.Escopos)
		// a conta do canal já está ligada a outra empresa (o índice é global): sem dizer a qual
		err = db.UnicaEmConflito(err, "Esta conta do canal já está conectada a outra empresa. Desconecte-a na outra empresa antes de conectá-la nesta.")
	}
	if err != nil {
		return err
	}
	sel, err := s.cofre.Selar(authctx.Atual(ctx).TenantID, id, cred)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO mkt_credenciais (id, tenant_id, conta_id, access_cifrado, refresh_cifrado, expira_em, refresh_expira_em)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)
		ON CONFLICT (conta_id) DO UPDATE SET access_cifrado = EXCLUDED.access_cifrado, refresh_cifrado = EXCLUDED.refresh_cifrado, expira_em = EXCLUDED.expira_em,
			refresh_expira_em = EXCLUDED.refresh_expira_em, versao = mkt_credenciais.versao + 1, renovada_em = now()`,
		uuid.Must(uuid.NewV7()), id, sel.Acesso, sel.Renovacao, sel.ExpiraEm, sel.RenovacaoExpiraEm); err != nil {
		return err
	}
	acao, msg := "conectada", "Conta conectada."
	if reconexao {
		acao, msg = "reconectada", "Conta reconectada."
	}
	if err := audit.Log(ctx, tx, "canal_conta", id, acao, map[string]any{"canal": canal, "loja_id": loja}); err != nil {
		return err
	}
	if err := s.registrar(ctx, tx, id, acao, "info", msg, nil); err != nil {
		return err
	}
	// primeira busca: pedidos recentes e a lista de anúncios
	return s.enfileirar(ctx, tx, id, JobSync, "", "sync", map[string]any{"anuncios": true}, s.agora())
}

// Desconectar apaga as credenciais e para os jobs da conta; pedidos e vínculos ficam (histórico).
func (s *Service) Desconectar(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, PermConfigurar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		ref, situacao, err := s.confereConta(ctx, tx, id)
		if err != nil {
			return err
		}
		if situacao == SituacaoDesconectada {
			return nil
		}
		return s.desconectarTx(ctx, tx, ref, "desconectada", "Conta desconectada.")
	})
}

// desconectarTx apaga as credenciais e para os jobs e os avisos de trabalho da conta; pedidos e vínculos ficam (histórico). Não confere
// permissão: quem chama já conferiu (Desconectar) ou age pelo canal (aviso de desinstalação). Os avisos de privacidade seguem na fila.
func (s *Service) desconectarTx(ctx context.Context, tx pgx.Tx, ref ContaRef, acao, msg string) error {
	id := ref.ID
	if _, err := tx.Exec(ctx, `DELETE FROM mkt_credenciais WHERE conta_id = $1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE mkt_jobs SET estado = 'falhou', erro_publico = 'A conta foi desconectada.', concluido_em = now(), reservado_ate = NULL
		WHERE conta_id = $1 AND estado IN ('pendente', 'reservado')`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE mkt_avisos SET estado = 'falhou', erro = 'conta desconectada', processado_em = now(), reservado_ate = NULL
		WHERE conta_id = $1 AND estado IN ('pendente', 'reservado') AND topico NOT LIKE 'privacidade\_%' AND topico <> $2`, id, TopicoDesinstalado); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE mkt_contas SET situacao = 'desconectada', erro_codigo = '', erro_msg = '', updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	if err := audit.Log(ctx, tx, "canal_conta", id, acao, map[string]any{"canal": ref.Canal}); err != nil {
		return err
	}
	return s.registrar(ctx, tx, id, acao, "info", msg, nil)
}

// SincronizarAgora força a consulta da conta (pedidos e anúncios) sem esperar o intervalo.
func (s *Service) SincronizarAgora(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, PermSincronizar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, situacao, err := s.confereConta(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := erroDaConta(situacao, "sincronizar"); err != nil {
			return err
		}
		if err := s.enfileirar(ctx, tx, id, JobSync, "", "sync", map[string]any{"anuncios": true}, s.agora()); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "canal_conta", id, "sincronizacao_pedida", nil)
	})
}

// ---------- atividade ----------

type AtividadeCanal struct {
	ID       uuid.UUID      `json:"id"`
	ContaID  uuid.UUID      `json:"conta_id"`
	Canal    string         `json:"canal"`
	Apelido  string         `json:"apelido"`
	Tipo     string         `json:"tipo"`
	Nivel    string         `json:"nivel" enum:"info,aviso,erro"`
	Mensagem string         `json:"mensagem"`
	Detalhe  map[string]any `json:"detalhe,omitempty" type:"object"`
	Em       time.Time      `json:"em"`
}

type PaginaAtividadeCanal struct {
	Items   []AtividadeCanal `json:"items"`
	Total   int              `json:"total"`
	Page    int              `json:"page"`
	PerPage int              `json:"per_page"`
}

type FiltroAtividade struct {
	ContaID uuid.UUID
	Nivel   string
	Page    int
	PerPage int
}

// ListarAtividade devolve o registro de atividade (mais novo primeiro) das contas das lojas a que a pessoa tem acesso.
func (s *Service) ListarAtividade(ctx context.Context, f FiltroAtividade) (PaginaAtividadeCanal, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return PaginaAtividadeCanal{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	out := PaginaAtividadeCanal{Items: []AtividadeCanal{}, Page: f.Page, PerPage: f.PerPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		c := db.NovasCondicoes()
		if f.ContaID != uuid.Nil {
			c.Add("g.conta_id = ?", f.ContaID)
		}
		if f.Nivel != "" {
			c.Add("g.nivel = ?", f.Nivel)
		}
		if restrito {
			c.Add("c.loja_id = ANY(?)", lojas)
		}
		w := ""
		if len(c.Onde) > 0 {
			w = " WHERE " + strings.Join(c.Onde, " AND ")
		}
		from := ` FROM mkt_log g JOIN mkt_contas c ON c.id = g.conta_id` + w
		if err := tx.QueryRow(ctx, `SELECT count(*)`+from, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT g.id, g.conta_id, c.canal, c.apelido, g.tipo, g.nivel, g.mensagem, g.detalhe, g.em`+from+
			` ORDER BY g.em DESC, g.id DESC`+limite, c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a AtividadeCanal
			if err := rows.Scan(&a.ID, &a.ContaID, &a.Canal, &a.Apelido, &a.Tipo, &a.Nivel, &a.Mensagem, &a.Detalhe, &a.Em); err != nil {
				return err
			}
			out.Items = append(out.Items, a)
		}
		return rows.Err()
	})
	return out, err
}

// registrar grava uma linha na atividade da conta. O detalhe nunca leva token nem dado do comprador.
func (s *Service) registrar(ctx context.Context, tx pgx.Tx, conta uuid.UUID, tipo, nivel, msg string, detalhe map[string]any) error {
	if detalhe == nil {
		detalhe = map[string]any{}
	}
	_, err := tx.Exec(ctx, `INSERT INTO mkt_log (id, tenant_id, conta_id, tipo, nivel, mensagem, detalhe) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
		uuid.Must(uuid.NewV7()), conta, tipo, nivel, msg, detalhe)
	return err
}

// AjustarConfig altera a configuração do service (esperas, lotes, tentativas). Só os testes usam; chame antes de rodar os trabalhadores.
func (s *Service) AjustarConfig(f func(*Config)) {
	antes := s.cfg.AvisosPorMin
	f(&s.cfg)
	s.cfg = s.cfg.comPadroes()
	if s.cfg.AvisosPorMin != antes {
		s.avisosLim = limite.NovoLimitador(s.cfg.AvisosPorMin, time.Minute)
	}
}
