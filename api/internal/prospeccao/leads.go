package prospeccao

// CRM-G10 · Entrada de leads. O lead é a MESMA ficha da prospecção (campo `origem`): o formulário público, o contato novo no
// WhatsApp, a planilha e a API caem todos em `registrarLead`, que confere repetido (telefone ou e-mail), distribui pela região
// (CRM-G02, `cadastros.VendedorDaRegiao`) e grava. Sem região que cubra o endereço, o lead fica «sem dono» (fila do gestor);
// lead de fora da área de atuação não é descartado.

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/platform/turnstile"
)

// Origens da ficha: de onde a prospecção veio.
const (
	OrigemCampo      = "campo"
	OrigemFormulario = "formulario"
	OrigemWhatsApp   = "whatsapp"
	OrigemPlanilha   = "planilha"
	OrigemAPI        = "api"
)

var rotuloOrigem = map[string]string{
	OrigemCampo: "Campo", OrigemFormulario: "Formulário público", OrigemWhatsApp: "WhatsApp", OrigemPlanilha: "Planilha", OrigemAPI: "API",
}

// Lead é o que as quatro entradas entregam; `registrarLead` faz o resto.
type Lead struct {
	Origem        string
	LojaID        uuid.UUID
	Ator          uuid.UUID // quem registrou (vazio no formulário público e no WhatsApp)
	Nome          string
	Telefone      string
	Email         string
	Cidade, UF    string
	Bairro        string
	Mensagem      string
	Consentimento bool // o formulário registra o aceite (LGPD)
}

// ResultadoLead diz o que aconteceu com o lead entregue.
type ResultadoLead struct {
	ID               uuid.UUID  `json:"id"`
	Novo             bool       `json:"novo" doc:"false: já existia uma prospecção com o mesmo telefone ou e-mail; os dados novos entraram nela"`
	ClienteExistente bool       `json:"cliente_existente" doc:"O telefone ou e-mail já é de um cliente: a ficha foi criada mesmo assim e marcada no histórico"`
	VendedorID       *uuid.UUID `json:"vendedor_id" doc:"Vendedor da região; vazio: sem dono"`
}

var reNaoDigito = regexp.MustCompile(`\D`)

// foneChave devolve os 8 últimos dígitos do telefone (ignora o nono dígito) e o DDD, quando há. Mesma regra da caixa de conversas.
func foneChave(tel string) (fim, ddd string) {
	d := reNaoDigito.ReplaceAllString(tel, "")
	if len(d) >= 12 && strings.HasPrefix(d, "55") {
		d = d[2:]
	}
	if len(d) < 8 {
		return "", ""
	}
	if len(d) >= 10 {
		ddd = d[:2]
	}
	return d[len(d)-8:], ddd
}

// limpar apara e confere os campos. Cada mensagem é fixa (nunca repete o que a pessoa digitou).
func (l *Lead) limpar() apperr.Fields {
	f := apperr.Fields{}
	l.Nome = texto.UmaLinha(l.Nome)
	l.Telefone = texto.UmaLinha(l.Telefone)
	l.Email = texto.NormalizarEmail(l.Email)
	l.Cidade, l.Bairro = texto.UmaLinha(l.Cidade), texto.UmaLinha(l.Bairro)
	l.UF = strings.ToUpper(texto.UmaLinha(l.UF))
	l.Mensagem = strings.TrimSpace(apperr.LimpaControle(l.Mensagem))
	if l.Nome == "" || len([]rune(l.Nome)) > 160 {
		f.Add("nome", "Informe o nome (até 160 caracteres).")
	}
	digitos := reNaoDigito.ReplaceAllString(l.Telefone, "")
	if l.Telefone != "" && (len(digitos) < 8 || len(digitos) > 15 || len(l.Telefone) > 40) {
		f.Add("telefone", "Informe um telefone válido, com DDD.")
	}
	if l.Email != "" && !texto.EmailValido(l.Email) {
		f.Add("email", "Informe um e-mail válido.")
	}
	if l.Telefone == "" && l.Email == "" {
		f.Add("telefone", "Informe um telefone ou um e-mail para contato.")
	}
	if l.UF != "" && (len(l.UF) != 2 || strings.ContainsFunc(l.UF, func(r rune) bool { return r < 'A' || r > 'Z' })) {
		f.Add("uf", "Use a sigla da UF, como BA.")
	}
	if len([]rune(l.Cidade)) > 100 {
		f.Add("cidade", "Use até 100 caracteres.")
	}
	if len([]rune(l.Bairro)) > 100 {
		f.Add("bairro", "Use até 100 caracteres.")
	}
	if len([]rune(l.Mensagem)) > 1000 {
		f.Add("mensagem", "Use até 1000 caracteres.")
	}
	return f
}

// registrarLead é o ponto único de entrada dos leads. Roda na transação da empresa (o chamador já tem o tenant no contexto).
func (s *Service) registrarLead(ctx context.Context, tx pgx.Tx, l Lead) (ResultadoLead, error) {
	var out ResultadoLead
	if l.LojaID == uuid.Nil {
		return out, apperr.InvalidMsg("Escolha a loja que recebe os leads em Prospecção › Leads.")
	}
	// serializa com Criar: duas entradas do mesmo contato ao mesmo tempo não viram duas fichas
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('prospeccao:'||app_tenant()::text,0))`); err != nil {
		return out, err
	}
	fim, ddd := foneChave(l.Telefone)
	var existente uuid.UUID
	err := tx.QueryRow(ctx, `SELECT p.id FROM prospeccoes p
		WHERE p.cliente_id IS NULL AND (
		  ($1 <> '' AND p.telefone <> '' AND right(regexp_replace(p.telefone, '\D', '', 'g'), 8) = $1
		     AND ($2 = '' OR length(regexp_replace(p.telefone, '\D', '', 'g')) < 10
		          OR left(regexp_replace(regexp_replace(p.telefone, '\D', '', 'g'), '^55(\d{10,11})$', '\1'), 2) = $2))
		  OR ($3 <> '' AND lower(p.email) = $3))
		ORDER BY p.sem_interesse, p.criado_em, p.id LIMIT 1`, fim, ddd, l.Email).Scan(&existente)
	switch {
	case err == nil:
		// mescla: o que a ficha já tem fica; só o que estava vazio é completado
		if _, err := tx.Exec(ctx, `UPDATE prospeccoes SET
			telefone = CASE WHEN telefone = '' THEN $2 ELSE telefone END, email = CASE WHEN email = '' THEN $3 ELSE email END,
			cidade = CASE WHEN cidade = '' THEN $4 ELSE cidade END, uf = CASE WHEN uf = '' THEN $5 ELSE uf END,
			bairro = CASE WHEN bairro = '' THEN $6 ELSE bairro END, mensagem = CASE WHEN mensagem = '' THEN $7 ELSE mensagem END
			WHERE id = $1`, existente, l.Telefone, l.Email, l.Cidade, l.UF, l.Bairro, l.Mensagem); err != nil {
			return out, err
		}
		if err := evento(ctx, tx, existente, l.Ator, "contato_repetido", rotuloOrigem[l.Origem]); err != nil {
			return out, err
		}
		out.ID = existente
		out.VendedorID, err = vendedorDe(ctx, tx, existente)
		return out, err
	case !errors.Is(err, pgx.ErrNoRows):
		return out, err
	}

	var cliente string // «Cliente nº N»: o histórico da ficha não guarda o nome do cliente (a anonimização dele não alcança esta tabela)
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT 'Cliente nº ' || p.codigo FROM pessoas p WHERE p.deleted_at IS NULL AND p.papel = 'cliente'
		AND (($2 <> '' AND lower(p.email) = $2) OR ($1 <> '' AND EXISTS (SELECT 1 FROM unnest(ARRAY[p.celular, p.telefone]) n
		  WHERE right(regexp_replace(coalesce(n, ''), '\D', '', 'g'), 8) = $1)))
		ORDER BY p.ativo DESC, p.updated_at DESC LIMIT 1), '')`, fim, l.Email).Scan(&cliente); err != nil {
		return out, err
	}
	out.ClienteExistente = cliente != ""

	if l.Cidade != "" || l.Bairro != "" {
		out.VendedorID, err = vendedorAtivoDaRegiao(ctx, tx, endereco.Endereco{Bairro: l.Bairro, Cidade: l.Cidade, UF: l.UF})
		if err != nil {
			return out, err
		}
	}
	out.ID, out.Novo = uuid.Must(uuid.NewV7()), true
	var consentimento *time.Time
	if l.Consentimento {
		agora := time.Now()
		consentimento = &agora
	}
	if _, err := tx.Exec(ctx, `INSERT INTO prospeccoes(id,loja_id,criado_por,nome,telefone,email,cidade,uf,bairro,mensagem,origem,vendedor_id,consentimento_em)
		VALUES($1,$2,nullif($3::uuid,'00000000-0000-0000-0000-000000000000'),$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		out.ID, l.LojaID, l.Ator, l.Nome, l.Telefone, l.Email, l.Cidade, l.UF, l.Bairro, l.Mensagem, l.Origem, out.VendedorID, consentimento); err != nil {
		return out, err
	}
	if err := evento(ctx, tx, out.ID, l.Ator, "criada", rotuloOrigem[l.Origem]); err != nil {
		return out, err
	}
	if out.VendedorID != nil {
		if err := evento(ctx, tx, out.ID, l.Ator, "encaminhada", "Distribuída pela região"); err != nil {
			return out, err
		}
	}
	if out.ClienteExistente {
		if err := evento(ctx, tx, out.ID, l.Ator, "cliente_existente", cliente); err != nil {
			return out, err
		}
	}
	return out, nil
}

func vendedorDe(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*uuid.UUID, error) {
	var v *uuid.UUID
	err := tx.QueryRow(ctx, `SELECT vendedor_id FROM prospeccoes WHERE id = $1`, id).Scan(&v)
	return v, err
}

// vendedorAtivoDaRegiao: o vendedor da região mais específica, se ele ainda está ativo e com acesso ao sistema; senão, sem dono.
func vendedorAtivoDaRegiao(ctx context.Context, tx pgx.Tx, e endereco.Endereco) (*uuid.UUID, error) {
	v, err := cadastros.VendedorDaRegiao(ctx, tx, e)
	if err != nil || v == nil {
		return nil, err
	}
	var ativo bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM funcionarios WHERE id = $1 AND ativo AND deleted_at IS NULL AND user_id IS NOT NULL)`, *v).Scan(&ativo); err != nil || !ativo {
		return nil, err
	}
	return v, nil
}

// ---------- configuração da empresa ----------

// ConfigLeads é a configuração da entrada de leads da empresa. O link do formulário nunca volta aqui: só ao gerar.
type ConfigLeads struct {
	LojaID           *uuid.UUID `json:"loja_id,omitempty" doc:"Loja que recebe os leads (a ficha precisa de uma loja)"`
	FormularioAtivo  bool       `json:"formulario_ativo"`
	TemLink          bool       `json:"tem_link" doc:"Já existe um link do formulário (o endereço só é exibido na geração)"`
	Titulo           string     `json:"titulo" doc:"Título da página do formulário, escolhido pela empresa"`
	Texto            string     `json:"texto"`
	PedirEmail       bool       `json:"pedir_email"`
	PedirEndereco    bool       `json:"pedir_endereco" doc:"Pergunta cidade e UF, que decidem o vendedor pela região"`
	PedirMensagem    bool       `json:"pedir_mensagem"`
	WhatsappCriaLead bool       `json:"whatsapp_cria_lead" doc:"Contatos não clientes que escrevem no WhatsApp da empresa são registrados como lead"`
}

// ConfigLeadsEntrada é o corpo de PUT /campo/prospeccoes/leads/config.
type ConfigLeadsEntrada struct {
	LojaID           *uuid.UUID `json:"loja_id,omitempty"`
	FormularioAtivo  bool       `json:"formulario_ativo"`
	Titulo           string     `json:"titulo" maxLength:"80"`
	Texto            string     `json:"texto" maxLength:"300"`
	PedirEmail       bool       `json:"pedir_email"`
	PedirEndereco    bool       `json:"pedir_endereco"`
	PedirMensagem    bool       `json:"pedir_mensagem"`
	WhatsappCriaLead bool       `json:"whatsapp_cria_lead,omitempty" doc:"Omitido = desativado"`
}

// LinkLeads é o endereço do formulário, mostrado uma vez (o banco guarda só o hash).
type LinkLeads struct {
	URL   string `json:"url" doc:"Endereço do formulário público. Exibido apenas agora: gerar outro desativa este"`
	Token string `json:"token"`
}

const sqlConfigLeads = `SELECT loja_id, formulario_ativo, token_hash IS NOT NULL, titulo, texto, pedir_email, pedir_endereco, pedir_mensagem, whatsapp_cria_lead FROM leads_config`

func lerConfigLeads(ctx context.Context, tx pgx.Tx) (ConfigLeads, error) {
	c := ConfigLeads{PedirEmail: true, PedirEndereco: true, PedirMensagem: true}
	err := tx.QueryRow(ctx, sqlConfigLeads).Scan(&c.LojaID, &c.FormularioAtivo, &c.TemLink, &c.Titulo, &c.Texto, &c.PedirEmail, &c.PedirEndereco, &c.PedirMensagem, &c.WhatsappCriaLead)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, nil
	}
	return c, err
}

// ConfigLeads devolve a configuração (qualquer um com prospeccao.ver; o link não vem junto).
func (s *Service) ConfigLeads(ctx context.Context) (ConfigLeads, error) {
	var out ConfigLeads
	if err := perms.Require(ctx, PermVer); err != nil {
		return out, err
	}
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) (err error) {
		out, err = lerConfigLeads(ctx, tx)
		return err
	})
	return out, err
}

// SalvarConfigLeads grava a configuração (administrador).
func (s *Service) SalvarConfigLeads(ctx context.Context, in ConfigLeadsEntrada) (ConfigLeads, error) {
	var out ConfigLeads
	if err := admin(ctx); err != nil {
		return out, err
	}
	in.Titulo, in.Texto = texto.UmaLinha(in.Titulo), strings.TrimSpace(apperr.LimpaControle(in.Texto))
	f := apperr.Fields{}
	if len([]rune(in.Titulo)) > 80 {
		f.Add("titulo", "Use até 80 caracteres.")
	}
	if len([]rune(in.Texto)) > 300 {
		f.Add("texto", "Use até 300 caracteres.")
	}
	if (in.FormularioAtivo || in.WhatsappCriaLead) && in.LojaID == nil {
		f.Add("loja_id", "Escolha a loja que recebe os leads.")
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if in.LojaID != nil {
			var existe bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lojas WHERE id = $1)`, *in.LojaID).Scan(&existe); err != nil {
				return err
			}
			if !existe {
				return apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
			}
		}
		// o CHECK da tabela vale também para a linha proposta do INSERT (antes do ON CONFLICT): ela leva o hash que já existe
		var temLink bool
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT token_hash IS NOT NULL FROM leads_config), false)`).Scan(&temLink); err != nil {
			return err
		}
		if in.FormularioAtivo && !temLink {
			return apperr.Invalid(map[string]string{"formulario_ativo": "Gere o link do formulário antes de ativá-lo."})
		}
		if _, err := tx.Exec(ctx, `INSERT INTO leads_config(loja_id, formulario_ativo, titulo, texto, pedir_email, pedir_endereco, pedir_mensagem, whatsapp_cria_lead, token_hash)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,(SELECT token_hash FROM leads_config))
			ON CONFLICT (tenant_id) DO UPDATE SET loja_id = EXCLUDED.loja_id, formulario_ativo = EXCLUDED.formulario_ativo, titulo = EXCLUDED.titulo,
			  texto = EXCLUDED.texto, pedir_email = EXCLUDED.pedir_email, pedir_endereco = EXCLUDED.pedir_endereco, pedir_mensagem = EXCLUDED.pedir_mensagem,
			  whatsapp_cria_lead = EXCLUDED.whatsapp_cria_lead, atualizado_em = now()`,
			in.LojaID, in.FormularioAtivo, in.Titulo, in.Texto, in.PedirEmail, in.PedirEndereco, in.PedirMensagem, in.WhatsappCriaLead); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "leads_config", uuid.Nil, "atualizada", map[string]any{"formulario_ativo": in.FormularioAtivo, "whatsapp_cria_lead": in.WhatsappCriaLead}); err != nil {
			return err
		}
		var err error
		out, err = lerConfigLeads(ctx, tx)
		return err
	})
	return out, err
}

// GerarLinkLeads cria (ou troca) o link do formulário e o devolve uma vez. O link anterior deixa de valer na hora.
func (s *Service) GerarLinkLeads(ctx context.Context) (LinkLeads, error) {
	var out LinkLeads
	if err := admin(ctx); err != nil {
		return out, err
	}
	tok := token.URL(32)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO leads_config(token_hash) VALUES($1)
			ON CONFLICT (tenant_id) DO UPDATE SET token_hash = EXCLUDED.token_hash, atualizado_em = now()`, hashLink(tok)); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "leads_config", uuid.Nil, "link_gerado", nil)
	})
	if err != nil {
		return out, err
	}
	return LinkLeads{URL: strings.TrimRight(s.appURL, "/") + "/lead/" + tok, Token: tok}, nil
}

func hashLink(tok string) []byte { return token.Hash(strings.TrimSpace(tok)) }

// ---------- criar lead (API e MCP) ----------

// LeadInput é o corpo de POST /campo/prospeccoes/leads (e da ferramenta MCP criar_lead).
type LeadInput struct {
	Nome     string `json:"nome" minLength:"1" maxLength:"160"`
	Telefone string `json:"telefone,omitempty" maxLength:"40"`
	Email    string `json:"email,omitempty" maxLength:"254"`
	Cidade   string `json:"cidade,omitempty" maxLength:"100"`
	UF       string `json:"uf,omitempty" maxLength:"2"`
	Bairro   string `json:"bairro,omitempty" maxLength:"100"`
	Mensagem string `json:"mensagem,omitempty" maxLength:"1000"`
}

// lojaDosLeads é a loja que recebe o lead digitado por uma pessoa ou agente: a da sessão e, sem ela (chave de API), a que a empresa
// escolheu em Prospecção › Leads. Sem nenhuma das duas, a pessoa precisa configurar.
func lojaDosLeads(ctx context.Context, tx pgx.Tx) (uuid.UUID, error) {
	if l := authctx.Atual(ctx).LojaID; l != uuid.Nil {
		return l, nil
	}
	cfg, err := lerConfigLeads(ctx, tx)
	if err != nil {
		return uuid.Nil, err
	}
	if cfg.LojaID == nil {
		return uuid.Nil, apperr.InvalidMsg("Escolha a loja que recebe os leads em Prospecção › Leads.")
	}
	return *cfg.LojaID, nil
}

// CriarLead registra um lead que alguém já tem (por exemplo, de uma conversa): mesmas regras do formulário, na loja do usuário.
func (s *Service) CriarLead(ctx context.Context, in LeadInput) (ResultadoLead, error) {
	var out ResultadoLead
	if err := perms.Require(ctx, PermEditar); err != nil {
		return out, err
	}
	l := Lead{Origem: OrigemAPI, Ator: usuario(ctx), Nome: in.Nome, Telefone: in.Telefone, Email: in.Email, Cidade: in.Cidade, UF: in.UF, Bairro: in.Bairro, Mensagem: in.Mensagem}
	if err := l.limpar().Err(); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if l.LojaID, err = lojaDosLeads(ctx, tx); err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, l.LojaID); err != nil {
			return err
		}
		out, err = s.registrarLead(ctx, tx, l)
		return err
	})
	return out, err
}

// ---------- contato novo no WhatsApp ----------

// LeadDoWhatsApp é o gancho da caixa de conversas (mensageria.Service.AoContatoNovo): o número que escreve pela primeira vez e não é
// cliente vira lead, se a empresa ligou isso. Roda na transação da mensagem; repetir o mesmo número só soma uma linha no histórico.
func (s *Service) LeadDoWhatsApp(ctx context.Context, tx pgx.Tx, c mensageria.ContatoNovo) error {
	cfg, err := lerConfigLeads(ctx, tx)
	if err != nil || !cfg.WhatsappCriaLead || cfg.LojaID == nil {
		return err
	}
	nome := texto.UmaLinha(c.Nome)
	if nome == "" {
		nome = "Contato do WhatsApp"
	}
	_, err = s.registrarLead(ctx, tx, Lead{Origem: OrigemWhatsApp, LojaID: *cfg.LojaID, Nome: texto.Limitar(nome, 160), Telefone: "+" + c.Contato})
	return err
}

// ---------- formulário público ----------

const (
	formulariosPorIPHora      = 10
	formulariosPorEmpresaHora = 120
	leiturasPorEnvio          = 5 // quem abre a página raramente envia: o teto de aberturas é 5 vezes o de envios
)

// FormularioLeadPublico é o que a página pública vê: só o que a empresa escolheu mostrar. Nada do cadastro da empresa vai junto.
type FormularioLeadPublico struct {
	Titulo             string `json:"titulo"`
	Texto              string `json:"texto"`
	PedirEmail         bool   `json:"pedir_email"`
	PedirEndereco      bool   `json:"pedir_endereco"`
	PedirMensagem      bool   `json:"pedir_mensagem"`
	TextoConsentimento string `json:"texto_consentimento"`
	TurnstileSiteKey   string `json:"turnstile_site_key,omitempty" doc:"Vazio: a página não exige o desafio"`
}

// FormularioLeadEntrada é o corpo do envio. `site` é a armadilha para robôs: pessoa nenhuma o vê nem o preenche.
type FormularioLeadEntrada struct {
	Nome           string `json:"nome" maxLength:"160"`
	Telefone       string `json:"telefone,omitempty" maxLength:"40"`
	Email          string `json:"email,omitempty" maxLength:"254"`
	Cidade         string `json:"cidade,omitempty" maxLength:"100"`
	UF             string `json:"uf,omitempty" maxLength:"2"`
	Bairro         string `json:"bairro,omitempty" maxLength:"100"`
	Mensagem       string `json:"mensagem,omitempty" maxLength:"1000"`
	Consentimento  bool   `json:"consentimento" doc:"A pessoa aceitou ser contatada (obrigatório)"`
	Site           string `json:"site,omitempty" maxLength:"200" doc:"Campo escondido: robôs o preenchem; deixe vazio"`
	TurnstileToken string `json:"turnstile_token,omitempty" maxLength:"2048"`
}

// FormularioLeadResposta é a mesma resposta para lead novo, repetido ou descartado como robô: ninguém descobre o que já está cadastrado.
type FormularioLeadResposta struct {
	Recebido bool `json:"recebido"`
}

const textoConsentimento = "Concordo em receber contato da empresa por telefone, WhatsApp ou e-mail sobre esta solicitação. Os dados serão usados apenas para essa finalidade (LGPD)."

// comoFormulario acha a empresa pelo hash do link e roda fn nela. Link inexistente, trocado ou desligado dão o mesmo 404.
func (s *Service) comoFormulario(ctx context.Context, tok string, fn func(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error) error {
	var tenant, loja uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, loja_id FROM app_link_lead($1)`, hashLink(tok)).Scan(&tenant, &loja)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("Formulário")
	}
	if err != nil {
		return err // falha do banco não vira «link inválido»
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, LojaID: loja, Nome: "Formulário público", Tipo: "cliente", Canal: "link"})
	return s.db.Tx(ctx, func(tx pgx.Tx) error { return fn(ctx, tx, loja) })
}

// FormularioPublico devolve os textos e campos da página do link.
func (s *Service) FormularioPublico(ctx context.Context, tok string) (FormularioLeadPublico, error) {
	var out FormularioLeadPublico
	if retry, ok := s.limiteLerIP.Permitir("ip|" + limite.ChaveIP(authctx.IP(ctx))); !ok {
		return out, apperr.TooManyRequests("Muitas tentativas. Tente novamente em instantes.", retry)
	}
	if retry, ok := s.limiteLerLink.Permitir("meta|" + hexHash(tok)); !ok {
		return out, apperr.TooManyRequests("Muitas tentativas. Tente novamente em instantes.", retry)
	}
	err := s.comoFormulario(ctx, tok, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		c, err := lerConfigLeads(ctx, tx)
		if err != nil {
			return err
		}
		out = FormularioLeadPublico{Titulo: c.Titulo, Texto: c.Texto, PedirEmail: c.PedirEmail, PedirEndereco: c.PedirEndereco, PedirMensagem: c.PedirMensagem,
			TextoConsentimento: textoConsentimento, TurnstileSiteKey: s.verificador().ChaveSite()}
		return nil
	})
	return out, err
}

func hexHash(tok string) string { return token.HashHex(strings.TrimSpace(tok)) }

// EnviarFormulario recebe o formulário público. Ordem das defesas: limite por IP, limite por empresa (pelo hash do link, antes de
// qualquer consulta), armadilha, desafio Turnstile, só então o link e os campos. Nenhum dado digitado volta na resposta nem vai ao log.
func (s *Service) EnviarFormulario(ctx context.Context, tok string, in FormularioLeadEntrada) (FormularioLeadResposta, error) {
	ok := FormularioLeadResposta{Recebido: true}
	ip := authctx.IP(ctx)
	if retry, permitido := s.limiteIP.Permitir("ip|" + limite.ChaveIP(ip)); !permitido {
		return FormularioLeadResposta{}, apperr.TooManyRequests("Muitas tentativas. Tente novamente em instantes.", retry)
	}
	if retry, permitido := s.limiteEmpresa.Permitir("envio|" + hexHash(tok)); !permitido {
		return FormularioLeadResposta{}, apperr.TooManyRequests("Muitas tentativas. Tente novamente em instantes.", retry)
	}
	if strings.TrimSpace(in.Site) != "" {
		slog.InfoContext(ctx, "leads: formulário descartado pela armadilha") // sem IP, sem texto: só o fato
		return ok, nil
	}
	if err := s.verificador().VerificarAcao(ctx, in.TurnstileToken, ip, turnstile.AcaoLead); err != nil {
		return FormularioLeadResposta{}, err
	}
	l := Lead{Origem: OrigemFormulario, Nome: in.Nome, Telefone: in.Telefone, Email: in.Email, Cidade: in.Cidade, UF: in.UF, Bairro: in.Bairro, Mensagem: in.Mensagem, Consentimento: in.Consentimento}
	f := l.limpar()
	if !in.Consentimento {
		f.Add("consentimento", "Aceite o contato para enviar.")
	}
	err := s.comoFormulario(ctx, tok, func(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error {
		c, err := lerConfigLeads(ctx, tx)
		if err != nil {
			return err
		}
		// o que a empresa não pergunta não é aceito: o corpo sob medida não grava campo escondido
		if !c.PedirEmail {
			l.Email = ""
		}
		if !c.PedirEndereco {
			l.Cidade, l.UF, l.Bairro = "", "", ""
		}
		if !c.PedirMensagem {
			l.Mensagem = ""
		}
		if l.Telefone == "" && l.Email == "" {
			f.Add("telefone", "Informe um telefone para contato.")
		}
		if err := f.Err(); err != nil {
			return err
		}
		l.LojaID = loja
		_, err = s.registrarLead(ctx, tx, l)
		return err
	})
	if err != nil {
		return FormularioLeadResposta{}, err
	}
	return ok, nil
}
