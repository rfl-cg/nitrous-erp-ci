package mensageria

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/whatsapp"
	"nitrous/api/internal/platform/whatsapp/graph"
)

// Permissao exigida pela configuração dos canais, pelo consentimento e pela leitura da fila (HTTP e MCP).
const Permissao = "config.canais"

// Service cuida dos canais, do consentimento e da fila de saída. HTTP, MCP e as automações chamam estes mesmos métodos.
type Service struct {
	db    *db.DB
	cofre *segredo.Cofre

	mu         sync.RWMutex
	provedores map[string]Provedor
	controles  map[string]ControleInstancia // provedores que sabem conectar a instância da empresa (CH)

	agora func() time.Time

	// MaxInstancias é o teto de números (instâncias da Evolution) ativos na plataforma; 0 usa MaxInstanciasPadrao.
	MaxInstancias int
	// ApagarArquivo remove um arquivo do armazenamento (retenção dos PDFs enviados); nil desliga a limpeza.
	ApagarArquivo func(ctx context.Context, ref string) error
	// Arquivos guarda o que o cliente manda (foto, áudio, documento). nil = só a marca «[imagem]» fica na conversa.
	Arquivos   storage.Storage
	vagasMidia chan struct{}
	// a fila de download na memória (o que falta baixar está no banco): cada arquivo uma vez, com vagas por empresa
	midiaMu         sync.Mutex
	midiaNaFila     map[uuid.UUID]bool
	midiaPorEmpresa map[uuid.UUID]chan struct{}
	// AoFaltarEspaco toca o sino quando o espaço dos arquivos das conversas está acabando. evento identifica o fato (não repete).
	AoFaltarEspaco func(ctx context.Context, tx pgx.Tx, evento uuid.UUID, mensagem string) error
	// noEnvio confere, por origem, se o assunto do aviso com hora marcada ainda vale (ConferirNoEnvio).
	noEnvio map[string]ConferenciaNoEnvio

	limConectar limitadorConectar

	// AoReceber é chamado para cada mensagem de cliente nova gravada na caixa de conversas (CH-IA: a resposta automática). Roda no
	// mesmo ctx do webhook, que a empresa já carrega; quem implementa não pode demorar nem falhar o webhook (trabalho pesado em outra goroutine).
	AoReceber func(ctx context.Context, e EntradaNova)

	// Credenciais (WhatsApp oficial) devolve as credenciais já abertas da conexão do provedor na empresa do ctx, guardadas cifradas na Central de
	// integrações; ErroSemConexao quando não há conexão. nil = o WhatsApp oficial não está ligado neste servidor.
	Credenciais func(ctx context.Context, provedor, numero string) (map[string]string, error)
	// URLWebhookOficial é o endereço público que a Meta chama (sem o «?pid=»); vazio = sem WhatsApp oficial.
	URLWebhookOficial string

	// AoContatoNovo (CRM-G10) é chamado, na transação da mensagem, quando um número que não é cliente abre a conversa. Erro volta
	// só para o log: a mensagem do cliente já está salva. nil = nada acontece.
	AoContatoNovo func(ctx context.Context, tx pgx.Tx, c ContatoNovo) error
}

func New(d *db.DB, cofre *segredo.Cofre) *Service {
	return &Service{db: d, cofre: cofre, provedores: map[string]Provedor{}, controles: map[string]ControleInstancia{}, agora: time.Now, vagasMidia: make(chan struct{}, downloadsJunto),
		midiaNaFila: map[uuid.UUID]bool{}, midiaPorEmpresa: map[uuid.UUID]chan struct{}{}, noEnvio: map[string]ConferenciaNoEnvio{}}
}

// ConferenciaNoEnvio diz, na transação da empresa, se o assunto (origem_id) de um aviso com hora marcada ainda está em aberto.
type ConferenciaNoEnvio func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error)

// ConferirNoEnvio liga a conferência dos avisos de uma origem. Quem a tem não é descartado no horário de silêncio: espera o fim dele
// (se couber no prazo do aviso) e, na hora de sair, só sai se o assunto continuar em aberto. Registre na subida.
func (s *Service) ConferirNoEnvio(origem string, f ConferenciaNoEnvio) { s.noEnvio[origem] = f }

// RegistrarProvedor liga um provedor (outro com o mesmo nome é substituído). Registre na subida.
func (s *Service) RegistrarProvedor(p Provedor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.provedores[p.Nome()] = p
	if c, ok := p.(ControleInstancia); ok {
		s.controles[p.Nome()] = c
	}
}

func (s *Service) provedor(nome string) Provedor {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.provedores[nome]
}

// provedoresDe lista os nomes dos provedores implementados que atendem o tipo de canal.
func (s *Service) provedoresDe(tipo string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []string{}
	for nome, p := range s.provedores {
		if p.Disponivel() && slices.Contains(p.Tipos(), tipo) {
			out = append(out, nome)
		}
	}
	slices.Sort(out)
	return out
}

func (s *Service) exigir(ctx context.Context) error { return perms.Require(ctx, Permissao) }

// A fila, os canais (sem credenciais) e o histórico de consentimento também podem ser lidos por quem só tem config.canais.ver (escopo de leitura do MCP, MCP-36).
func (s *Service) exigirVer(ctx context.Context) error {
	return perms.Require(ctx, Permissao+"|"+Permissao+".ver")
}

// ---------- Canais ----------

// CanalMensagem é a configuração de um tipo de canal da empresa. As credenciais nunca saem.
type CanalMensagem struct {
	ID              *uuid.UUID `json:"id" doc:"Vazio: o canal ainda não foi configurado"`
	Tipo            string     `json:"tipo" enum:"whatsapp,telegram"`
	Provedor        string     `json:"provedor" doc:"Vazio: sem provedor escolhido"`
	Ativo           bool       `json:"ativo"`
	Remetente       string     `json:"remetente"`
	TemCredenciais  bool       `json:"tem_credenciais"`
	LimitePorMinuto int        `json:"limite_por_minuto"`
	// CH: regras de envio do canal.
	SilencioInicio      string     `json:"silencio_inicio" doc:"HH:MM; vazio = sem horário de silêncio. Mensagens a clientes esperam o fim do silêncio"`
	SilencioFim         string     `json:"silencio_fim" doc:"HH:MM"`
	LimitePorDia        int        `json:"limite_por_dia" doc:"Mensagens por 24 h no canal"`
	LimitePorContatoDia int        `json:"limite_por_contato_dia" doc:"Mensagens a clientes por contato em 24 h"`
	CobrancaAtiva       bool       `json:"cobranca_ativa" doc:"A régua de cobrança também manda os lembretes por este canal"`
	TemInstancia        bool       `json:"tem_instancia" doc:"O canal já tem um número para conectar (provedor evolution)"`
	Disponiveis         []string   `json:"provedores_disponiveis" doc:"Provedores implementados para este tipo; vazio = em breve"`
	CriadoEm            *time.Time `json:"criado_em"`
	AtualizadoEm        *time.Time `json:"atualizado_em"`
}

// CanalMensagemInput cria ou altera o canal do tipo informado no caminho.
type CanalMensagemInput struct {
	Provedor        string            `json:"provedor" enum:"fake,whatsmeow,telegram_bot,evolution,meta_cloud"`
	Ativo           bool              `json:"ativo" doc:"Ligar exige um provedor implementado"`
	Remetente       string            `json:"remetente,omitempty" required:"false" maxLength:"120"`
	Credenciais     map[string]string `json:"credenciais,omitempty" required:"false" doc:"Só escrita; vazio mantém as que já existem"`
	LimitePorMinuto int               `json:"limite_por_minuto,omitempty" required:"false" minimum:"1" maximum:"600" doc:"Mensagens por minuto neste canal (padrão 20)"`
	// CH: omitido = mantém o valor atual.
	SilencioInicio      *string `json:"silencio_inicio,omitempty" required:"false" doc:"HH:MM; vazio desliga o silêncio"`
	SilencioFim         *string `json:"silencio_fim,omitempty" required:"false" doc:"HH:MM"`
	LimitePorDia        *int    `json:"limite_por_dia,omitempty" required:"false" minimum:"1" maximum:"5000"`
	LimitePorContatoDia *int    `json:"limite_por_contato_dia,omitempty" required:"false" minimum:"1" maximum:"50"`
	CobrancaAtiva       *bool   `json:"cobranca_ativa,omitempty" required:"false"`
	// LimparCredenciais apaga as credenciais guardadas (Telegram: volta do bot próprio para o bot da plataforma). Uso interno.
	LimparCredenciais bool `json:"-"`
}

func contextoCred(tenant, id uuid.UUID) string {
	return "msgcanal:" + tenant.String() + ":" + id.String()
}

const colunasCanal = `id, tipo, provedor, ativo, remetente, credenciais_cifradas IS NOT NULL, limite_por_minuto, criado_em, atualizado_em,
	coalesce(to_char(silencio_inicio, 'HH24:MI'), ''), coalesce(to_char(silencio_fim, 'HH24:MI'), ''), limite_por_dia, limite_por_contato_dia, cobranca_ativa, instancia IS NOT NULL`

func (s *Service) lerCanal(r pgx.Row) (CanalMensagem, error) {
	var c CanalMensagem
	var id uuid.UUID
	var criado, atual time.Time
	if err := r.Scan(&id, &c.Tipo, &c.Provedor, &c.Ativo, &c.Remetente, &c.TemCredenciais, &c.LimitePorMinuto, &criado, &atual,
		&c.SilencioInicio, &c.SilencioFim, &c.LimitePorDia, &c.LimitePorContatoDia, &c.CobrancaAtiva, &c.TemInstancia); err != nil {
		return c, err
	}
	c.ID, c.CriadoEm, c.AtualizadoEm = &id, &criado, &atual
	c.Disponiveis = s.provedoresDe(c.Tipo)
	return c, nil
}

// Canais devolve sempre os dois tipos: o configurado ou um vazio («em breve», sem provedor).
func (s *Service) Canais(ctx context.Context) ([]CanalMensagem, error) {
	if err := s.exigirVer(ctx); err != nil {
		return nil, err
	}
	out := []CanalMensagem{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, tipo := range []string{CanalWhatsApp, CanalTelegram} {
			c, err := s.lerCanal(tx.QueryRow(ctx, `SELECT `+colunasCanal+` FROM msg_canais WHERE tipo = $1`, tipo))
			if err == pgx.ErrNoRows {
				c = CanalMensagem{Tipo: tipo, LimitePorMinuto: 20, LimitePorDia: 300, LimitePorContatoDia: 3, Disponiveis: s.provedoresDe(tipo)}
			} else if err != nil {
				return err
			}
			out = append(out, c)
		}
		return nil
	})
	return out, err
}

func provedorServe(prov, tipo string) bool {
	switch prov {
	case ProvedorFake:
		return true
	case ProvedorWhatsmeow, ProvedorEvolution, ProvedorMetaCloud:
		return tipo == CanalWhatsApp
	case ProvedorTelegramBot:
		return tipo == CanalTelegram
	}
	return false
}

// SalvarCanal cria ou altera o canal do tipo. Ligar exige provedor implementado (o falso só fora de produção, pois só ele é registrado lá).
func (s *Service) SalvarCanal(ctx context.Context, tipo string, in CanalMensagemInput, versao *time.Time) (CanalMensagem, error) {
	if err := s.exigir(ctx); err != nil {
		return CanalMensagem{}, err
	}
	if !canalValido(tipo) {
		return CanalMensagem{}, apperr.InvalidMsg("Tipo de canal inválido.")
	}
	if !provedorServe(in.Provedor, tipo) {
		return CanalMensagem{}, apperr.InvalidMsg("Este provedor não atende o canal escolhido.")
	}
	in.Remetente = strings.TrimSpace(in.Remetente)
	if in.LimitePorMinuto == 0 {
		in.LimitePorMinuto = 20
	}
	if in.Ativo {
		if p := s.provedor(in.Provedor); p == nil || !p.Disponivel() {
			return CanalMensagem{}, apperr.Conflict("Este provedor ainda não está disponível: o canal só liga quando o adaptador existir.")
		}
	}
	if err := validarRegras(&in); err != nil {
		return CanalMensagem{}, err
	}
	p := authctx.Atual(ctx)
	var out CanalMensagem
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		var cifAtual []byte
		err := tx.QueryRow(ctx, `SELECT id, credenciais_cifradas FROM msg_canais WHERE tipo = $1 FOR UPDATE`, tipo).Scan(&id, &cifAtual)
		novo := err == pgx.ErrNoRows
		if err != nil && !novo {
			return err
		}
		reg := regrasPadrao()
		if !novo {
			atual, err := canalDoTipo(ctx, tx, tipo)
			if err != nil {
				return err
			}
			reg = atual.regras()
		}
		reg.aplicar(in)
		if novo {
			id = uuid.Must(uuid.NewV7())
		} else if err := edicao.ConferirLinha(ctx, tx, versao, "Canal de mensagem", `SELECT atualizado_em FROM msg_canais WHERE id = $1`, id); err != nil {
			return err
		}
		cif := cifAtual
		if in.LimparCredenciais {
			cif = nil
		}
		if len(in.Credenciais) > 0 {
			if s.cofre == nil {
				return apperr.Conflict(segredo.ErrNaoConfigurado.Error())
			}
			raw, _ := json.Marshal(in.Credenciais)
			if cif, err = s.cofre.Cifrar(raw, contextoCred(p.TenantID, id)); err != nil {
				return err
			}
		}
		acao := "atualizado"
		if novo {
			acao = "criado"
			var inst *string
			if tipo == CanalWhatsApp {
				n := novaInstancia()
				inst = &n
			}
			_, err = tx.Exec(ctx, `INSERT INTO msg_canais (id, tenant_id, tipo, provedor, ativo, remetente, credenciais_cifradas, limite_por_minuto, criado_por_nome,
				instancia, silencio_inicio, silencio_fim, limite_por_dia, limite_por_contato_dia, cobranca_ativa)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, nullif($10, '')::time, nullif($11, '')::time, $12, $13, $14)`,
				id, tipo, in.Provedor, in.Ativo, in.Remetente, cif, in.LimitePorMinuto, p.Nome, inst, reg.inicio, reg.fim, reg.dia, reg.contato, reg.cobranca)
		} else {
			_, err = tx.Exec(ctx, `UPDATE msg_canais SET provedor = $2, ativo = $3, remetente = $4, credenciais_cifradas = $5, limite_por_minuto = $6,
				silencio_inicio = nullif($7, '')::time, silencio_fim = nullif($8, '')::time, limite_por_dia = $9, limite_por_contato_dia = $10, cobranca_ativa = $11,
				instancia = CASE WHEN instancia IS NULL AND tipo = 'whatsapp' THEN $12 ELSE instancia END,
				atualizado_em = greatest(clock_timestamp(), atualizado_em + interval '1 microsecond') WHERE id = $1`,
				id, in.Provedor, in.Ativo, in.Remetente, cif, in.LimitePorMinuto, reg.inicio, reg.fim, reg.dia, reg.contato, reg.cobranca, novaInstancia())
		}
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "canal_mensagem", id, acao, map[string]any{"tipo": tipo, "provedor": in.Provedor, "ativo": in.Ativo, "credenciais_alteradas": len(in.Credenciais) > 0,
			"silencio": reg.inicio + "-" + reg.fim, "limite_dia": reg.dia, "limite_contato_dia": reg.contato, "cobranca_ativa": reg.cobranca}); err != nil {
			return err
		}
		out, err = s.lerCanal(tx.QueryRow(ctx, `SELECT `+colunasCanal+` FROM msg_canais WHERE id = $1`, id))
		return err
	})
	return out, err
}

type canalInterno struct {
	id        uuid.UUID
	tipo      string
	provedor  string
	ativo     bool
	remetente string
	cifrado   []byte
	limite    int
	instancia string
	criada    bool // a instância existe na Evolution (conta no teto da plataforma)
	reg       regrasCanal
}

func canalDoTipo(ctx context.Context, tx pgx.Tx, tipo string) (*canalInterno, error) {
	var c canalInterno
	err := tx.QueryRow(ctx, `SELECT id, tipo, provedor, ativo, remetente, credenciais_cifradas, limite_por_minuto, coalesce(instancia, ''),
		coalesce(to_char(silencio_inicio, 'HH24:MI'), ''), coalesce(to_char(silencio_fim, 'HH24:MI'), ''), limite_por_dia, limite_por_contato_dia, cobranca_ativa, instancia_criada
		FROM msg_canais WHERE tipo = $1`, tipo).
		Scan(&c.id, &c.tipo, &c.provedor, &c.ativo, &c.remetente, &c.cifrado, &c.limite, &c.instancia,
			&c.reg.inicio, &c.reg.fim, &c.reg.dia, &c.reg.contato, &c.reg.cobranca, &c.criada)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &c, err
}

// EnviaTextoLivre diz, na transação de quem chama, se o canal está ligado e manda texto a quem ainda não escreveu (o
// WhatsApp oficial só manda texto livre dentro da janela de 24 h).
func EnviaTextoLivre(ctx context.Context, tx pgx.Tx, tipo string) (bool, error) {
	c, err := canalDoTipo(ctx, tx, tipo)
	return c != nil && c.ativo && c.provedor != ProvedorMetaCloud, err
}

// CanalAtivo diz se a empresa tem o tipo de canal ligado: quem automatiza o envio só enfileira quando for verdade.
func (s *Service) CanalAtivo(ctx context.Context, tipo string) (bool, error) {
	var ok bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, tipo)
		ok = c != nil && c.ativo
		return err
	})
	return ok, err
}

// CanalEmSilencio diz se o canal está agora no horário de silêncio da empresa (Brasília). A resposta a quem escreveu primeiro sai mesmo
// assim (uma pessoa responde quando quer), mas a resposta AUTOMÁTICA (CH-IA) respeita o silêncio: ninguém recebe uma máquina de madrugada.
func (s *Service) CanalEmSilencio(ctx context.Context, tipo string) (bool, error) {
	fim, err := s.FimDoSilencio(ctx, tipo)
	return !fim.IsZero(), err
}

// FimDoSilencio devolve quando termina o horário de silêncio em curso no canal; zero = agora não é horário de silêncio.
func (s *Service) FimDoSilencio(ctx context.Context, tipo string) (time.Time, error) {
	var fim time.Time
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, tipo)
		if c != nil {
			if em, ate := c.reg.emSilencio(s.agora()); em {
				fim = ate
			}
		}
		return err
	})
	return fim, err
}

// ---------- ConsentimentoMensagem ----------

const (
	ConsentimentoConcedido = "concedido"
	ConsentimentoRevogado  = "revogado"
)

var origensConsentimento = []string{"manual", "formulario", "resposta_do_contato", "importacao", "api"}

// ConsentimentoMensagem é um registro do histórico (quem, quando, canal e origem). O estado atual é o mais novo do contato.
type ConsentimentoMensagem struct {
	ID            uuid.UUID  `json:"id"`
	Canal         string     `json:"canal" enum:"whatsapp,telegram"`
	Contato       string     `json:"contato" doc:"Telefone com 55 e DDD (WhatsApp) ou id do Telegram"`
	Situacao      string     `json:"situacao" enum:"concedido,revogado"`
	Origem        string     `json:"origem" enum:"manual,formulario,resposta_do_contato,importacao,api"`
	PessoaID      *uuid.UUID `json:"pessoa_id"`
	Observacao    string     `json:"observacao"`
	RegistradoPor string     `json:"registrado_por"`
	RegistradoEm  time.Time  `json:"registrado_em"`
}

type ConsentimentoMensagemInput struct {
	Canal      string     `json:"canal" enum:"whatsapp,telegram"`
	Contato    string     `json:"contato" minLength:"3" maxLength:"64"`
	Situacao   string     `json:"situacao" enum:"concedido,revogado"`
	Origem     string     `json:"origem,omitempty" required:"false" enum:"manual,formulario,resposta_do_contato,importacao,api" doc:"Padrão: manual"`
	PessoaID   *uuid.UUID `json:"pessoa_id,omitempty" required:"false"`
	Observacao string     `json:"observacao,omitempty" required:"false" maxLength:"300"`
}

// ConsentimentoVigente diz se o contato tem consentimento concedido agora.
func ConsentimentoVigente(ctx context.Context, tx pgx.Tx, canal, contato string) (bool, error) {
	var sit string
	err := tx.QueryRow(ctx, `SELECT situacao FROM msg_consentimentos WHERE canal_tipo = $1 AND contato = $2 ORDER BY registrado_em DESC, id DESC LIMIT 1`, canal, contato).Scan(&sit)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return sit == ConsentimentoConcedido, err
}

func gravarConsentimento(ctx context.Context, tx pgx.Tx, canal, contato, situacao, origem string, pessoa *uuid.UUID, obs string) (uuid.UUID, error) {
	p := authctx.Atual(ctx)
	id := uuid.Must(uuid.NewV7())
	if pessoa != nil {
		ok, err := db.ExistemTodos(ctx, tx, db.PessoasComExcluidas, []uuid.UUID{*pessoa})
		if err != nil || !ok {
			if err == nil {
				err = apperr.NotFound("Pessoa")
			}
			return id, err
		}
	}
	var por *uuid.UUID
	if a := p.AtorID(); a != uuid.Nil {
		por = &a
	}
	if _, err := tx.Exec(ctx, `INSERT INTO msg_consentimentos (id, tenant_id, canal_tipo, contato, situacao, origem, pessoa_id, observacao, registrado_por_id, registrado_por_nome)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)`, id, canal, contato, situacao, origem, pessoa, obs, por, p.Nome); err != nil {
		return id, err
	}
	// A auditoria não leva o contato (dado pessoal): o registro completo está em msg_consentimentos.
	return id, audit.Log(ctx, tx, "consentimento_mensagem", id, situacao, map[string]any{"canal": canal, "origem": origem})
}

// RegistrarConsentimento acrescenta um registro ao histórico do contato.
func (s *Service) RegistrarConsentimento(ctx context.Context, in ConsentimentoMensagemInput) (ConsentimentoMensagem, error) {
	if err := s.exigir(ctx); err != nil {
		return ConsentimentoMensagem{}, err
	}
	if !canalValido(in.Canal) {
		return ConsentimentoMensagem{}, apperr.InvalidMsg("Canal inválido.")
	}
	contato, err := NormalizarContato(in.Canal, in.Contato)
	if err != nil {
		return ConsentimentoMensagem{}, apperr.InvalidMsg(err.Error())
	}
	if in.Origem == "" {
		in.Origem = "manual"
	}
	if !slices.Contains(origensConsentimento, in.Origem) || (in.Situacao != ConsentimentoConcedido && in.Situacao != ConsentimentoRevogado) {
		return ConsentimentoMensagem{}, apperr.InvalidMsg("Situação ou origem inválida.")
	}
	var out ConsentimentoMensagem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		obs := strings.TrimSpace(in.Observacao)
		if in.Situacao == ConsentimentoConcedido {
			saiu, err := saiuPorResposta(ctx, tx, in.Canal, contato)
			if err != nil {
				return err
			}
			if saiu && (in.Origem != "manual" || obs == "") {
				return apperr.InvalidMsg("O cliente pediu para sair. Para reativar, registre um consentimento manual e informe o motivo na observação.")
			}
			if saiu {
				obs = "Reativação manual após pedido de saída: " + obs
			}
		}
		id, err := gravarConsentimento(ctx, tx, in.Canal, contato, in.Situacao, in.Origem, in.PessoaID, obs)
		if err != nil {
			return err
		}
		out, err = lerConsentimento(tx.QueryRow(ctx, colunasConsent+` WHERE id = $1`, id))
		return err
	})
	return out, err
}

const colunasConsent = `SELECT id, canal_tipo, contato, situacao, origem, pessoa_id, observacao, registrado_por_nome, registrado_em FROM msg_consentimentos`

func lerConsentimento(r pgx.Row) (ConsentimentoMensagem, error) {
	var c ConsentimentoMensagem
	err := r.Scan(&c.ID, &c.Canal, &c.Contato, &c.Situacao, &c.Origem, &c.PessoaID, &c.Observacao, &c.RegistradoPor, &c.RegistradoEm)
	return c, err
}

// ConsentimentosDe lista o histórico de um contato, do mais novo para o mais antigo.
func (s *Service) ConsentimentosDe(ctx context.Context, canal, contato string) ([]ConsentimentoMensagem, error) {
	if err := s.exigirVer(ctx); err != nil {
		return nil, err
	}
	c, err := NormalizarContato(canal, contato)
	if err != nil {
		return nil, apperr.InvalidMsg(err.Error())
	}
	out := []ConsentimentoMensagem{}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, colunasConsent+` WHERE canal_tipo = $1 AND contato = $2 ORDER BY registrado_em DESC, id DESC LIMIT 200`, canal, c)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ConsentimentoMensagem, error) { return lerConsentimento(r) })
		return err
	})
	return out, err
}

var palavrasSair = []string{"sair", "parar", "pare", "stop", "cancelar", "descadastrar", "nao quero receber", "não quero receber"}

// pedeSair diz se o texto do contato é um pedido de saída (vale para a resposta entregue pelo adaptador e para a caixa de conversas).
func pedeSair(texto string) bool {
	return slices.Contains(palavrasSair, strings.Trim(strings.ToLower(strings.TrimSpace(texto)), " .!"))
}

// RegistrarRespostaEntrante é o ponto de encaixe do opt-out: o adaptador chama quando o contato responde. «SAIR», «PARAR»,
// «STOP»… revogam o consentimento (origem resposta_do_contato) e as mensagens pendentes dele passam a ser bloqueadas no envio.
// Devolve true quando revogou. O ctx precisa levar a empresa (authctx.Principal.TenantID).
func (s *Service) RegistrarRespostaEntrante(ctx context.Context, canal, contato, texto string) (bool, error) {
	if !pedeSair(texto) {
		return false, nil
	}
	c, err := NormalizarContato(canal, contato)
	if err != nil {
		return false, apperr.InvalidMsg(err.Error())
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := gravarConsentimento(ctx, tx, canal, c, ConsentimentoRevogado, "resposta_do_contato", nil, "")
		return err
	})
	return err == nil, err
}

// ---------- Fila ----------

// Entrada é um pedido de envio. Chave é obrigatória e única por empresa: repetir a chamada não duplica a mensagem.
type Entrada struct {
	Canal       string
	Finalidade  string // padrão: cliente
	Tipo        string // padrão: texto
	Destino     string
	Texto       string
	ArquivoRef  string
	ArquivoNome string
	ArquivoTipo string
	Chave       string
	Origem      string
	OrigemID    *uuid.UUID
	// CH: quem é o contato (para a caixa de conversas). Vazios: acha o cliente pelo telefone.
	Nome     string
	PessoaID *uuid.UUID
	Botoes   [][]Botao // botões embutidos (Telegram); os dados de cada botão já vêm assinados por quem enfileira
	// Modelo (WhatsApp oficial): envia um modelo aprovado pela Meta, que vale fora da janela de 24 h. Texto leva o corpo já preenchido (é o que
	// a conversa mostra) e Categoria a do modelo (utility, marketing ou authentication). Em outro provedor é recusado.
	Modelo    *ModeloEnvio
	Categoria string
	// ExpiraEm marca um aviso com hora marcada: no envio ele é decidido de novo (prazo, SAIR, silêncio) e, se não couber mais, é
	// encerrado em vez de adiado. nil: sem prazo, como sempre.
	ExpiraEm *time.Time
	// MaxTentativas do envio; zero = o padrão da fila.
	MaxTentativas int
	// reserva: a linha já nasce reservada por quem chamou, para a rodada não pegá-la antes (EnviarSigiloso).
	reserva *uuid.UUID
}

// ErroCanalInativo: a empresa não tem o canal ligado. Quem automatiza ignora este erro.
var ErroCanalInativo = apperr.Conflict("O canal de mensagens não está configurado ou está desligado.")

// MensagemFila é uma mensagem da fila para exibição. O destino sai mascarado e o texto não sai.
type MensagemFila struct {
	ID         uuid.UUID  `json:"id"`
	Canal      string     `json:"canal" enum:"whatsapp,telegram"`
	Finalidade string     `json:"finalidade" enum:"cliente,equipe,resposta"`
	Tipo       string     `json:"tipo" enum:"texto,documento,imagem"`
	Destino    string     `json:"destino" doc:"Mascarado"`
	Estado     string     `json:"estado" enum:"pendente,em_andamento,enviada,entregue,lida,morta,bloqueada"`
	Tentativas int        `json:"tentativas"`
	Erro       string     `json:"erro"`
	Origem     string     `json:"origem"`
	OrigemID   *uuid.UUID `json:"origem_id"`
	Duplicada  bool       `json:"duplicada,omitempty" doc:"A chave de idempotência já existia: nada novo foi enfileirado"`
	ProximaEm  *time.Time `json:"proxima_em"`
	CriadoEm   time.Time  `json:"criado_em"`
	EnviadoEm  *time.Time `json:"enviado_em"`
	EntregueEm *time.Time `json:"entregue_em"`
	Categoria  string     `json:"categoria,omitempty" required:"false" enum:"service,utility,marketing,authentication," doc:"Categoria de cobrança da Meta (WhatsApp oficial): service é a resposta livre dentro das 24 h; vazio quando o provedor não cobra por categoria"`
}

// MascararContato esconde o contato nas listas (LGPD), com as máscaras que o resto do sistema já usa (SEG-24):
//   - telefone do Brasil, celular ou fixo, com ou sem +55 → a máscara do IAM (whatsapp.Mascarar): «(71) •••••-7777»;
//   - e-mail (algo antes do «@») → a máscara da auditoria (texto.MascararEmailASCII): «a***@nitrous.test»;
//   - o resto (Telegram, número de fora): até 6 runas, só asterisco; acima disso, no máximo 40% à mostra,
//     min(4, n/5) runas de cada ponta: 9 runas viram «a*******i».
//
// Conta em runas, não em bytes: cortar um contato com acento ao meio daria UTF-8 inválido (ROB-31). ASCII sai igual.
// O «@» na 1.ª posição (usuário do Telegram) não é e-mail: cai na regra geral.
func MascararContato(c string) string {
	if e164, err := whatsapp.NormalizarTelefone(c); err == nil {
		return whatsapp.Mascarar(e164)
	}
	if strings.LastIndex(c, "@") > 0 {
		return texto.MascararEmailASCII(c)
	}
	return mascararGeral(c)
}

// mascararContatoDoCanal é o MascararContato da fila: no Telegram o destino é um chat id (ou @usuário), nunca
// telefone ou e-mail. Um id de 10 dígitos como «7123456789» passaria por telefone fixo e mostraria 60% dos dígitos.
func mascararContatoDoCanal(canal, c string) string {
	if canal == CanalTelegram {
		return mascararGeral(c)
	}
	return MascararContato(c)
}

// mascararGeral mostra no máximo 40%: até 6 runas, só asterisco; acima disso, min(4, n/5) runas de cada ponta.
func mascararGeral(c string) string {
	r := []rune(c)
	n := len(r)
	if n <= 6 {
		return strings.Repeat("*", n)
	}
	k := min(4, n/5)
	return string(r[:k]) + strings.Repeat("*", n-2*k) + string(r[n-k:])
}

const colunasItem = `id, canal_tipo, finalidade, tipo_mensagem, destino, estado, tentativas, erro, origem, origem_id, proxima_em, criado_em, enviado_em, entregue_em, coalesce(categoria, '')`

func lerItem(r pgx.Row) (MensagemFila, error) {
	var i MensagemFila
	err := r.Scan(&i.ID, &i.Canal, &i.Finalidade, &i.Tipo, &i.Destino, &i.Estado, &i.Tentativas, &i.Erro, &i.Origem, &i.OrigemID, &i.ProximaEm, &i.CriadoEm, &i.EnviadoEm, &i.EntregueEm, &i.Categoria)
	i.Destino = mascararContatoDoCanal(i.Canal, i.Destino)
	if i.Estado != EstadoPendente && i.Estado != EstadoEmAndamento {
		i.ProximaEm = nil
	}
	return i, err
}

// Enfileirar grava a mensagem na fila (a entrega acontece em segundo plano). Sem permissão própria: quem chama já
// autorizou a ação. Sem canal ligado devolve ErroCanalInativo. Cliente sem consentimento fica «bloqueada», visível na fila.
func (s *Service) Enfileirar(ctx context.Context, e Entrada) (MensagemFila, error) {
	if e.Finalidade == "" {
		e.Finalidade = FinalidadeCliente
	}
	if e.Tipo == "" {
		e.Tipo = TipoTexto
	}
	e.Chave = strings.TrimSpace(e.Chave)
	switch {
	case !canalValido(e.Canal):
		return MensagemFila{}, apperr.InvalidMsg("Canal inválido.")
	case e.Chave == "" || len(e.Chave) > 200:
		return MensagemFila{}, apperr.InvalidMsg("A chave de idempotência é obrigatória (até 200 caracteres).")
	case e.Finalidade != FinalidadeCliente && e.Finalidade != FinalidadeEquipe && e.Finalidade != FinalidadeResposta:
		return MensagemFila{}, apperr.InvalidMsg("Finalidade inválida.")
	case e.Tipo != TipoTexto && e.Tipo != TipoDocumento && e.Tipo != TipoImagem:
		return MensagemFila{}, apperr.InvalidMsg("Tipo de mensagem inválido.")
	case e.Tipo == TipoTexto && strings.TrimSpace(e.Texto) == "":
		return MensagemFila{}, apperr.InvalidMsg("A mensagem está vazia.")
	case e.Tipo != TipoTexto && e.ArquivoRef == "":
		return MensagemFila{}, apperr.InvalidMsg("Informe o arquivo da mensagem.")
	}
	destino, err := NormalizarContato(e.Canal, e.Destino)
	if err != nil {
		return MensagemFila{}, apperr.InvalidMsg(err.Error())
	}
	p := authctx.Atual(ctx)
	var botoesJSON []byte
	if len(e.Botoes) > 0 {
		botoesJSON, _ = json.Marshal(e.Botoes)
	}
	var out MensagemFila
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, e.Canal)
		if err != nil {
			return err
		}
		if c == nil || !c.ativo {
			return ErroCanalInativo
		}
		oficial := c.provedor == ProvedorMetaCloud
		if e.Modelo != nil && !oficial {
			return apperr.InvalidMsg("Modelo de mensagem só vale no WhatsApp oficial (provedor «WhatsApp oficial (Meta)» do canal).")
		}
		var categoria *string // custo: só o WhatsApp oficial cobra por categoria
		if oficial {
			cat := graph.CategoriaServico
			if e.Modelo != nil {
				cat = e.Categoria
				if cat == graph.CategoriaServico || !graph.CategoriaValida(cat) {
					return apperr.InvalidMsg("Informe a categoria do modelo: utilidade, marketing ou autenticação.")
				}
			}
			categoria = &cat
			// marketing é mensagem que parte da empresa mesmo dentro da janela: exige o consentimento e respeita silêncio e teto por contato
			if cat == graph.CategoriaMarketing && e.Finalidade == FinalidadeResposta {
				e.Finalidade = FinalidadeCliente
			}
		}
		estado, motivo := EstadoPendente, ""
		if e.Finalidade == FinalidadeCliente {
			ok, err := ConsentimentoVigente(ctx, tx, e.Canal, destino)
			if err != nil {
				return err
			}
			if !ok {
				estado, motivo = EstadoBloqueada, MotivoSemConsent
			}
		}
		if e.Finalidade == FinalidadeResposta {
			if rev, err := consentimentoRevogado(ctx, tx, e.Canal, destino); err != nil {
				return err
			} else if rev {
				return apperr.Conflict("O contato pediu para não receber mensagens.")
			}
			janela, err := janelaAberta(ctx, tx, c.id, destino)
			if err != nil {
				return err
			}
			if !janela {
				return apperr.Conflict("A janela de 24 h desta conversa fechou: o contato precisa escrever de novo (ou use uma mensagem com consentimento).")
			}
		}
		// WhatsApp oficial: texto livre e arquivo só dentro da janela de 24 h; fora dela só modelo aprovado. A automação que não tem modelo
		// vê a mensagem «bloqueada» na fila (com o motivo), em vez de uma recusa que quebraria o fluxo dela.
		if oficial && e.Modelo == nil && e.Finalidade != FinalidadeResposta && estado == EstadoPendente {
			janela, err := janelaAberta(ctx, tx, c.id, destino)
			if err != nil {
				return err
			}
			if !janela {
				estado, motivo = EstadoBloqueada, MotivoForaJanelaOficial
			}
		}
		var modeloNome, modeloIdioma string
		var modeloVars []byte
		if e.Modelo != nil {
			modeloNome, modeloIdioma = e.Modelo.Nome, e.Modelo.Idioma
			modeloVars, _ = json.Marshal(e.Modelo.Variaveis)
		}
		id := uuid.Must(uuid.NewV7())
		n, err := tx.Exec(ctx, `INSERT INTO msg_outbox (id, tenant_id, canal_id, canal_tipo, finalidade, tipo_mensagem, destino, texto, arquivo_ref, arquivo_nome, arquivo_tipo,
			chave_idempotencia, origem, origem_id, estado, erro, criado_por_nome, botoes, categoria, modelo_nome, modelo_idioma, modelo_vars, expira_em, max_tentativas,
			tentativas, reserva_token, reservado_ate)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, CASE WHEN $24::uuid IS NOT NULL AND $14::text = 'pendente' THEN 'em_andamento' ELSE $14::text END,
			$15, $16, $17, $18, $19, $20, $21, $22, coalesce(nullif($23::int, 0), 6), -- 6: o padrão da coluna (0204)
			CASE WHEN $24::uuid IS NULL THEN 0 ELSE 1 END, $24::uuid, CASE WHEN $24::uuid IS NOT NULL THEN now() + $25::interval END)
			ON CONFLICT (tenant_id, chave_idempotencia) DO NOTHING`,
			id, c.id, e.Canal, e.Finalidade, e.Tipo, destino, e.Texto, e.ArquivoRef, e.ArquivoNome, e.ArquivoTipo, e.Chave, e.Origem, e.OrigemID, estado, motivo, p.Nome, botoesJSON,
			categoria, modeloNome, modeloIdioma, modeloVars, e.ExpiraEm, e.MaxTentativas, e.reserva, fmt.Sprintf("%d milliseconds", reservaEnvio.Milliseconds()))
		if err != nil {
			return err
		}
		if n.RowsAffected() == 0 {
			out, err = lerItem(tx.QueryRow(ctx, `SELECT `+colunasItem+` FROM msg_outbox WHERE chave_idempotencia = $1`, e.Chave))
			out.Duplicada = true
			return err
		}
		if err := audit.Log(ctx, tx, "mensagem", id, "enfileirada", map[string]any{"canal": e.Canal, "finalidade": e.Finalidade, "tipo": e.Tipo, "origem": e.Origem, "estado": estado}); err != nil {
			return err
		}
		if e.Canal == CanalWhatsApp && e.Finalidade != FinalidadeEquipe {
			if err := espelharSaida(ctx, tx, c.id, destino, e, id, p.Nome); err != nil {
				return err
			}
		}
		out, err = lerItem(tx.QueryRow(ctx, `SELECT `+colunasItem+` FROM msg_outbox WHERE id = $1`, id))
		return err
	})
	return out, err
}

// janelaAberta diz se o contato escreveu nas últimas 24 h (a janela de serviço): só nela o texto livre e o arquivo valem no WhatsApp oficial,
// e é nela que a resposta a quem escreveu primeiro dispensa o consentimento. É a conta de sempre, num lugar só (Enfileirar, envio e Responder).
func janelaAberta(ctx context.Context, tx pgx.Tx, canalID uuid.UUID, contato string) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM msg_conversas WHERE canal_id = $1 AND contato = $2 AND ultima_entrada_em > now() - interval '24 hours')`,
		canalID, contato).Scan(&ok)
	return ok, err
}

// Filtro da lista da fila.
type Filtro struct {
	Estado  string
	Canal   string
	Page    int
	PerPage int
}

type PaginaFila struct {
	Items   []MensagemFila `json:"items"`
	Total   int            `json:"total"`
	Page    int            `json:"page"`
	PerPage int            `json:"per_page"`
	// Resumo conta a fila inteira por estado (sem o filtro de estado), para a tela mostrar o que precisa de atenção.
	Resumo map[string]int `json:"resumo"`
}

// Fila lista as mensagens, da mais nova para a mais antiga.
func (s *Service) Fila(ctx context.Context, f Filtro) (PaginaFila, error) {
	if err := s.exigirVer(ctx); err != nil {
		return PaginaFila{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	out := PaginaFila{Items: []MensagemFila{}, Page: f.Page, PerPage: f.PerPage, Resumo: map[string]int{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		cd := db.NovasCondicoes("true")
		if f.Canal != "" {
			cd.Add("canal_tipo = ?", f.Canal)
		}
		rows, err := tx.Query(ctx, `SELECT estado, count(*) FROM msg_outbox WHERE `+strings.Join(cd.Onde, " AND ")+` GROUP BY estado`, cd.Args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var e string
			var n int
			if err := rows.Scan(&e, &n); err != nil {
				return err
			}
			out.Resumo[e] = n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if f.Estado != "" {
			cd.Add("estado = ?", f.Estado)
		}
		w := strings.Join(cd.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM msg_outbox WHERE `+w, cd.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(cd.Proximo())
		args := append(cd.Args, argsJ...)
		// x:ok sql: colunasItem é constante; w com $n; limite/janela por inteiros (db.Janela/SQLJanela), nunca texto
		rows, err = tx.Query(ctx, fmt.Sprintf(`SELECT `+colunasItem+` FROM msg_outbox WHERE %s ORDER BY criado_em DESC, id DESC`, w)+limite, args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (MensagemFila, error) { return lerItem(r) })
		return err
	})
	return out, err
}

// Reenviar devolve à fila uma mensagem morta ou bloqueada (zera as tentativas). O consentimento é conferido de novo no envio.
func (s *Service) Reenviar(ctx context.Context, id uuid.UUID) (MensagemFila, error) {
	if err := s.exigir(ctx); err != nil {
		return MensagemFila{}, err
	}
	var out MensagemFila
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		n, err := tx.Exec(ctx, `UPDATE msg_outbox SET estado = 'pendente', tentativas = 0, erro = '', proxima_em = now(), reservado_ate = NULL, atualizado_em = now()
			WHERE id = $1 AND estado IN ('morta', 'bloqueada') AND (expira_em IS NULL OR expira_em > $2)`, id, s.agora())
		if err != nil {
			return err
		}
		if n.RowsAffected() == 0 {
			var existe, venceu bool
			if err := tx.QueryRow(ctx, `SELECT count(*) > 0, coalesce(bool_or(estado IN ('morta', 'bloqueada') AND expira_em <= $2), false) FROM msg_outbox WHERE id = $1`, id, s.agora()).Scan(&existe, &venceu); err != nil {
				return err
			}
			if !existe {
				return apperr.NotFound("Mensagem")
			}
			if venceu {
				return apperr.Conflict("Este aviso tinha hora marcada e ela já passou: não dá para reenviar.")
			}
			return apperr.Conflict("Só dá para reenviar mensagem morta ou bloqueada.")
		}
		if err := audit.Log(ctx, tx, "mensagem", id, "reenviada", nil); err != nil {
			return err
		}
		out, err = lerItem(tx.QueryRow(ctx, `SELECT `+colunasItem+` FROM msg_outbox WHERE id = $1`, id))
		return err
	})
	return out, err
}

// RegistrarStatus é o retorno do provedor (entregue, lida, falhou) sobre uma mensagem já enviada, casada pelo id externo.
// O estado só avança (enviada → entregue → lida). O ctx precisa levar a empresa.
func (s *Service) RegistrarStatus(ctx context.Context, idExterno string, st Status) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		var estado string
		if err := tx.QueryRow(ctx, `SELECT id, estado FROM msg_outbox WHERE id_externo = $1 FOR UPDATE`, idExterno).Scan(&id, &estado); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Mensagem")
			}
			return err
		}
		switch {
		case st == StatusEntregue && estado == EstadoEnviada:
			_, err := tx.Exec(ctx, `UPDATE msg_outbox SET estado = 'entregue', entregue_em = now(), atualizado_em = now() WHERE id = $1`, id)
			return err
		case st == StatusLida && (estado == EstadoEnviada || estado == EstadoEntregue):
			_, err := tx.Exec(ctx, `UPDATE msg_outbox SET estado = 'lida', entregue_em = coalesce(entregue_em, now()), atualizado_em = now() WHERE id = $1`, id)
			return err
		case st == StatusFalhou && estado == EstadoEnviada:
			_, err := tx.Exec(ctx, `UPDATE msg_outbox SET estado = 'morta', erro = 'o provedor informou falha na entrega', pode_ter_enviado = true, atualizado_em = now() WHERE id = $1`, id)
			if err != nil {
				return err
			}
			return audit.Log(ctx, tx, "mensagem", id, "morta", map[string]any{"motivo": "falha informada pelo provedor"})
		}
		return nil
	})
}

// consentimentoRevogado diz se o registro mais novo do contato é uma revogação (quem nunca decidiu não conta).
func consentimentoRevogado(ctx context.Context, tx pgx.Tx, canal, contato string) (bool, error) {
	var sit string
	err := tx.QueryRow(ctx, `SELECT situacao FROM msg_consentimentos WHERE canal_tipo = $1 AND contato = $2 ORDER BY registrado_em DESC, id DESC LIMIT 1`, canal, contato).Scan(&sit)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return sit == ConsentimentoRevogado, err
}

// ConcederConsentimento registra o consentimento (origem manual) de quem já autorizou a ação por outro caminho: o vendedor que
// confirma, ao enviar o orçamento, que o cliente aceita receber por WhatsApp. Sem permissão própria: quem chama confere a sua
// (o histórico guarda quem, quando e a observação).
func (s *Service) ConcederConsentimento(ctx context.Context, contato string, pessoa *uuid.UUID, obs string) error {
	c, err := NormalizarContato(CanalWhatsApp, contato)
	if err != nil {
		return apperr.InvalidMsg(err.Error())
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if saiu, err := saiuPorResposta(ctx, tx, CanalWhatsApp, c); err != nil {
			return err
		} else if saiu {
			return apperr.Conflict(msgSaiu)
		}
		_, err := gravarConsentimento(ctx, tx, CanalWhatsApp, c, ConsentimentoConcedido, "manual", pessoa, obs)
		return err
	})
}

const msgSaiu = "O cliente pediu para não receber mensagens (respondeu SAIR) e não pode ser reativado por aqui. Só quem tem a permissão de canais pode registrar um novo consentimento dele, em Configurações › Canais de mensagem, informando o motivo."

// saiuPorResposta diz se o registro mais novo do contato é uma revogação feita por ele mesmo (SAIR, PARAR…). Esse pedido vale mais do que
// qualquer confirmação de vendedor ou de agente: só um novo consentimento manual de quem tem config.canais, com motivo, o desfaz.
func saiuPorResposta(ctx context.Context, tx pgx.Tx, canal, contato string) (bool, error) {
	var sit, origem string
	err := tx.QueryRow(ctx, `SELECT situacao, origem FROM msg_consentimentos WHERE canal_tipo = $1 AND contato = $2 ORDER BY registrado_em DESC, id DESC LIMIT 1`, canal, contato).Scan(&sit, &origem)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return sit == ConsentimentoRevogado && origem == "resposta_do_contato", err
}

// CobrancaAtiva diz se o canal de WhatsApp está ligado e com os lembretes de cobrança marcados (a régua só manda WhatsApp assim).
func (s *Service) CobrancaAtiva(ctx context.Context) (bool, error) {
	var ok bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, CanalWhatsApp)
		ok = c != nil && c.ativo && c.reg.cobranca
		return err
	})
	return ok, err
}

// TemConsentimento diz se o contato tem consentimento concedido agora (quem monta o envio avisa a pessoa antes de enfileirar).
func (s *Service) TemConsentimento(ctx context.Context, contato string) (bool, error) {
	c, err := NormalizarContato(CanalWhatsApp, contato)
	if err != nil {
		return false, apperr.InvalidMsg(err.Error())
	}
	var ok bool
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		ok, e = ConsentimentoVigente(ctx, tx, CanalWhatsApp, c)
		return e
	})
	return ok, err
}

// ContaDoCanal devolve o canal da empresa com as credenciais decifradas, para quem fala direto com o provedor (as respostas de
// uma conversa não passam pela fila). Uso interno: sem permissão própria, quem chama já autorizou. ok=false: sem canal ou desligado
// (desligado=true devolve também o canal desligado).
func (s *Service) ContaDoCanal(ctx context.Context, tipo string, desligado bool) (Conta, string, bool, error) {
	var conta Conta
	var provedor string
	var ok bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, tipo)
		if err != nil || c == nil || (!c.ativo && !desligado) {
			return err
		}
		provedor, ok = c.provedor, true
		conta, err = s.abrirConta(c, authctx.Atual(ctx).TenantID)
		return err
	})
	return conta, provedor, ok, err
}

// abrirConta decifra as credenciais do canal: o único caminho do cofre para o provedor, do envio da fila e das respostas diretas.
func (s *Service) abrirConta(c *canalInterno, tenant uuid.UUID) (Conta, error) {
	conta := Conta{Tipo: c.tipo, Remetente: c.remetente, Instancia: c.instancia}
	if len(c.cifrado) > 0 && s.cofre != nil {
		raw, err := s.cofre.Decifrar(c.cifrado, contextoCred(tenant, c.id))
		if err != nil {
			return Conta{}, Falha("credenciais_ilegiveis", "as credenciais do canal não abrem", err)
		}
		// ROB-72: credencial aberta mas ilegível não segue como «vazia» (o envio sairia sem credenciais e falharia longe da causa).
		if err := db.DecodificarJSON(raw, &conta.Credenciais, "msg_canais.credenciais"); err != nil {
			return Conta{}, Falha("credenciais_ilegiveis", "as credenciais do canal estão ilegíveis", err)
		}
	}
	return conta, nil
}

// ConsentimentoDoContato registra o consentimento (ou a revogação) dado pelo PRÓPRIO contato, num fluxo que o provedor
// conduziu (o toque em «Aceito» no bot). Sem permissão de usuário: quem chama já provou quem é o contato. O ctx leva a empresa.
func (s *Service) ConsentimentoDoContato(ctx context.Context, canal, contato, situacao string, pessoa *uuid.UUID, obs string) error {
	c, err := NormalizarContato(canal, contato)
	if err != nil {
		return apperr.InvalidMsg(err.Error())
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := gravarConsentimento(ctx, tx, canal, c, situacao, "resposta_do_contato", pessoa, obs)
		return err
	})
}

// RevogarConsentimentosDaPessoa acrescenta uma revogação a cada contato (WhatsApp ou Telegram) ligado à pessoa que ainda tem
// consentimento vigente: os contatos já registrados com o id dela e os telefones informados (CAD-02, direitos do titular).
// Devolve quantos contatos foram revogados. O histórico só acrescenta, como em RegistrarConsentimento.
func RevogarConsentimentosDaPessoa(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID, telefones []string, obs string) (int, error) {
	vistos := map[[2]string]bool{}
	var contatos [][2]string
	add := func(canal, contato string) {
		k := [2]string{canal, contato}
		if !vistos[k] {
			vistos[k] = true
			contatos = append(contatos, k)
		}
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT canal_tipo, contato FROM msg_consentimentos WHERE pessoa_id = $1`, pessoa)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var c [2]string
		if err := rows.Scan(&c[0], &c[1]); err != nil {
			rows.Close()
			return 0, err
		}
		add(c[0], c[1])
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, t := range telefones {
		if n, err := NormalizarContato(CanalWhatsApp, t); err == nil {
			add(CanalWhatsApp, n)
		}
	}
	revogados := 0
	for _, c := range contatos {
		vigente, err := ConsentimentoVigente(ctx, tx, c[0], c[1])
		if err != nil {
			return revogados, err
		}
		if !vigente {
			continue
		}
		if _, err := gravarConsentimento(ctx, tx, c[0], c[1], "revogado", "manual", &pessoa, obs); err != nil {
			return revogados, err
		}
		revogados++
	}
	return revogados, nil
}
