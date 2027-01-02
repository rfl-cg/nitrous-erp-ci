package vendas

import (
	"context"
	"errors"
	"fmt"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/linkpublico"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ---------- Envios (aba "Envios") ----------

type EnvioPedido struct {
	ID         uuid.UUID `json:"id"`
	CanalVenda string    `json:"canal" enum:"email,whatsapp,sms"`
	Destino    string    `json:"destino" sensivel:"contato"`
	Assunto    string    `json:"assunto"`
	Status     string    `json:"status" enum:"enviado,falhou,retido"`
	Erro       string    `json:"erro"`
	Automatico bool      `json:"automatico" doc:"Enviado pela automação da situação"`
	AtorNome   string    `json:"ator_nome"`
	CriadoEm   time.Time `json:"criado_em"`
}

type EnviarInput struct {
	CanalVenda string     `json:"canal,omitempty" required:"false" enum:"email,whatsapp," doc:"whatsapp apenas registra o envio feito pelo link wa.me"`
	Para       string     `json:"para,omitempty" required:"false" doc:"E-mail ou telefone. Vazio: do cadastro do cliente"`
	MensagemID *uuid.UUID `json:"mensagem_id,omitempty" required:"false" doc:"Vazio: mensagem padrão"`
}

type EnvioResultado struct {
	Enviados int      `json:"enviados"`
	Falhas   []string `json:"falhas"`
	SemEmail bool     `json:"sem_email" doc:"O servidor de e-mail não está configurado"`
	Texto    string   `json:"texto" doc:"Texto pronto (para WhatsApp)"`
	Link     string   `json:"link"`
	Destino  string   `json:"destino,omitempty" required:"false" sensivel:"contato" doc:"Para onde a mensagem foi, no envio de um documento só"`
}

func (s *Service) Envios(ctx context.Context, etapa string, id uuid.UUID) ([]EnvioPedido, error) {
	if err := perms.Require(ctx, perm(etapa, "ver")); err != nil {
		return nil, err
	}
	var out []EnvioPedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDoPedido(ctx, tx, id); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT e.id, e.canal, e.destino, coalesce(e.assunto,''), `+mensageria.SituacaoNoHistorico+`, `+mensageria.MotivoNoHistorico+`, e.automatico, coalesce(e.ator_nome,''), e.created_at
			FROM pedido_envios e WHERE e.pedido_id = $1 ORDER BY e.created_at DESC`, id)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[EnvioPedido])
		return err
	})
	if out == nil {
		out = []EnvioPedido{}
	}
	return out, err
}

// vars são as variáveis do texto enviado. Enviar é renovar o link: reviver (envio pedido por uma pessoa) cria um novo quando o
// anterior foi cancelado; o aviso automático vai sem link.
func (s *Service) vars(ctx context.Context, tx pgx.Tx, p Pedido, reviver bool) (map[string]string, error) {
	var empresa string
	if err := tx.QueryRow(ctx, `SELECT nome FROM tenants`).Scan(&empresa); err != nil {
		return nil, err
	}
	data := p.DataOrcamento
	if p.Etapa == Venda {
		data = p.DataVenda
	}
	if t, ok := br.DataISO(data); ok {
		data = br.DataBRDe(t)
	}
	nome := p.ClienteFantasia
	if nome == "" {
		nome = p.ClienteNome
	}
	tok, err := s.links.Renovar(ctx, tx, linkpublico.Pedido, p.ID, reviver)
	if err != nil {
		return nil, err
	}
	link := ""
	if tok != "" {
		link = s.link(tok)
	}
	return map[string]string{"nome_cliente": acesso.Texto(ctx, acesso.ClassePessoal, "nome", nome), "data": data, "valor_total": br.Virgula(p.Total), "codigo": fmt.Sprint(p.Numero()),
		"nome_empresa": empresa, "situacao": p.Situacao.Nome, "link": link, "vendedor": acesso.Texto(ctx, acesso.ClasseFuncionario, "nome", p.VendedorNome)}, nil
}

// Enviar manda o documento ao cliente por e-mail (ou registra o envio por WhatsApp) e grava em "Envios". Exige editar a etapa (a
// mesma permissão de Atualizar), não só ver (SEG-45): o envio fala com o cliente em nome da empresa.
func (s *Service) Enviar(ctx context.Context, etapa string, ids []uuid.UUID, in EnviarInput) (EnvioResultado, error) {
	if err := perms.Require(ctx, perm(etapa, "editar")); err != nil {
		return EnvioResultado{}, err
	}
	if in.CanalVenda == "" {
		in.CanalVenda = "email"
	}
	// configuração de e-mail resolvida antes da transação e envio fora dela (SMTP lento não segura conexão do banco)
	var envio mail.Sender
	if in.CanalVenda == "email" {
		var err error
		if envio, err = mail.Preparar(ctx, s.mail); err != nil {
			return EnvioResultado{}, err
		}
	}
	out := EnvioResultado{Falhas: []string{}, SemEmail: in.CanalVenda == "email" && (envio == nil || !envio.Ativo())}
	type registro struct {
		envio                   uuid.UUID
		id                      uuid.UUID
		canal, destino, assunto string
		msg                     *mail.Msg // nil: nada a enviar (WhatsApp)
		numero                  int64
	}
	var fila []registro
	var reserva envioReservado
	// A chave (GRAVA-77) é gravada nesta transação, antes de qualquer envio: a repetição não passa daqui para o servidor de e-mail.
	reserva, repetida, err := idempotencia.Criar(ctx, s.db, func(tx pgx.Tx) (envioReservado, error) {
		for _, id := range ids {
			p, err := obterPedido(ctx, tx, id, false)
			if err != nil {
				return reserva, err
			}
			v, err := s.vars(ctx, tx, p, true)
			if err != nil {
				return reserva, err
			}
			out.Link = v["link"]
			if in.CanalVenda == "whatsapp" {
				out.Texto = preencher(textoWhatsApp, v)
				destino := in.Para
				if destino == "" {
					destino = destinoWhatsAppCliente(ctx, tx, p.ClienteID)
				}
				fila = append(fila, registro{envio: uuid.Must(uuid.NewV7()), id: id, canal: "whatsapp", destino: destino, numero: p.Numero()})
				continue
			}
			m, err := mensagemPara(ctx, tx, p.Etapa, in.MensagemID)
			if err != nil {
				return reserva, err
			}
			para := strings.TrimSpace(in.Para)
			if para == "" {
				para = p.ClienteEmail
			}
			if para == "" {
				out.Falhas = append(out.Falhas, fmt.Sprintf("nº %d: o cliente não tem e-mail", p.Numero()))
				continue
			}
			if out.SemEmail {
				continue
			}
			assunto := preencher(m.Assunto, v)
			corpo := preencher(m.CorpoEmail, v)
			if !strings.Contains(m.CorpoEmail, "[link]") {
				corpo += "\n\n" + v["link"]
			}
			fila = append(fila, registro{envio: uuid.Must(uuid.NewV7()), id: id, canal: "email", destino: para, assunto: assunto, msg: comLogo(s.emailComLogo(ctx, tx, p.LojaID, mail.Msg{Para: para, Assunto: assunto, Corpo: corpo})), numero: p.Numero()})
		}
		if acessolog.Ativa(ctx, "vendas") {
			for _, item := range fila {
				if err := acessolog.Registrar(ctx, tx, acessolog.EventoAcesso{Tipo: acessolog.EventoEnviar, Dominio: "vendas", EntidadeID: item.id}); err != nil {
					return reserva, err
				}
			}
		}
		r := envioReservado{Em: time.Now(), Antes: out}
		r.Antes.Link, r.Antes.Texto = "", "" // o token do link não é guardado em claro
		for _, item := range fila {
			r.Itens = append(r.Itens, envioPlano{Envio: item.envio, Numero: item.numero})
		}
		return r, nil
	})
	if err != nil {
		return out, err
	}
	if repetida {
		return s.envioRepetido(ctx, ids, in.CanalVenda, reserva)
	}
	// Quem perdeu a conexão não interrompe o envio já reservado, nem deixa de gravar o que saiu.
	bg := context.WithoutCancel(ctx)
	for _, r := range fila {
		var erro error
		if r.msg != nil {
			limite, encerrar := context.WithTimeout(bg, prazoDaMensagem)
			erro = envio.Enviar(limite, *r.msg)
			encerrar()
		}
		if erro != nil {
			out.Falhas = append(out.Falhas, fmt.Sprintf("nº %d: %s", r.numero, erro.Error()))
		} else {
			out.Enviados++
			if len(ids) == 1 {
				out.Destino = r.destino
			}
		}
		// uma transação por mensagem: se algo falhar no meio, o que já saiu fica no histórico e o restante não é enviado
		limite, encerrar := context.WithTimeout(bg, prazoDoRegistro)
		err := s.db.Tx(limite, func(tx pgx.Tx) error {
			if err := registrarEnvioComID(limite, tx, r.envio, r.id, r.canal, r.destino, r.assunto, erro, false, nil); err != nil {
				return err
			}
			// o destino fica no histórico de envios do documento; no registro, só o canal. ID próprio: ver Anotar (aprovações)
			acao := "enviado_por_email"
			switch {
			case erro != nil:
				acao = "envio_falhou"
			case r.msg == nil:
				acao = "link_enviado_whatsapp"
			}
			return audit.Log(limite, tx, "pedido_envio", uuid.Must(uuid.NewV7()), acao, map[string]any{"pedido_id": r.id, "canal": r.canal})
		})
		encerrar()
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// envioRetido marca no histórico a mensagem que a fila segurou (nada saiu); o texto é o motivo mostrado à pessoa.
type envioRetido string

func (e envioRetido) Error() string { return string(e) }

// fila é a mensagem da mensageria, quando o envio passou por ela (WhatsApp): é o que deixa o histórico dizer «retido» depois.
func registrarEnvio(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, canal, destino, assunto string, erro error, auto bool, fila *uuid.UUID) error {
	return registrarEnvioComID(ctx, tx, uuid.Must(uuid.NewV7()), pedido, canal, destino, assunto, erro, auto, fila)
}

// registrarEnvioComID grava a linha com o id escolhido antes do envio (GRAVA-77).
func registrarEnvioComID(ctx context.Context, tx pgx.Tx, id, pedido uuid.UUID, canal, destino, assunto string, erro error, auto bool, fila *uuid.UUID) error {
	status, msg := "enviado", ""
	if erro != nil {
		status, msg = "falhou", erro.Error()
		var retido envioRetido
		if errors.As(erro, &retido) {
			status = "retido"
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO pedido_envios (id, tenant_id, pedido_id, canal, destino, assunto, status, erro, automatico, ator_nome, outbox_id)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10)`, id, pedido, canal, destino, num.Nz(assunto), status, num.Nz(msg), auto, num.Nz(authctx.Atual(ctx).Nome), fila)
	return err
}

// avisarSituacao: automação "Envio de mensagem" da situação (por e-mail; SMS/WhatsApp automáticos dependem de provedor).
// Roda depois do commit; uma falha fica registrada em "Envios" e não desfaz o documento.
func (s *Service) avisarSituacao(ctx context.Context, pedidoID, situacaoID uuid.UUID) {
	s.enfileirarSituacao(ctx, pedidoID, situacaoID)
	// Config ilegível (senha que não abre, banco) não some: a mensagem é montada e a falha fica em "Envios".
	envio, errCfg := mail.Preparar(ctx, s.mail)
	if errCfg == nil && (envio == nil || !envio.Ativo()) {
		return
	}
	var msg *mail.Msg
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		sit, err := obterSituacao(ctx, tx, situacaoID)
		if err != nil || !sit.EnviarMensagem {
			return err
		}
		p, err := obterPedido(ctx, tx, pedidoID, false)
		if err != nil || p.ClienteEmail == "" {
			return err
		}
		m, err := mensagemPara(ctx, tx, p.Etapa, sit.MensagemID)
		if err != nil {
			return err
		}
		v, err := s.vars(ctx, tx, p, false)
		if err != nil {
			return err
		}
		corpo := preencher(m.CorpoEmail, v)
		if !strings.Contains(m.CorpoEmail, "[link]") {
			corpo += "\n\n" + v["link"]
		}
		msg = comLogo(s.emailComLogo(ctx, tx, p.LojaID, mail.Msg{Para: p.ClienteEmail, Assunto: preencher(m.Assunto, v), Corpo: corpo}))
		return nil
	})
	if msg == nil {
		return
	}
	erro := errCfg
	if erro == nil {
		erro = envio.Enviar(ctx, *msg)
	}
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return registrarEnvio(ctx, tx, pedidoID, "email", msg.Para, msg.Assunto, erro, true, nil)
	})
}

// ---------- Link público (proposta / cobrança) ----------

type ItemPublico struct {
	Ordem       int    `json:"ordem" doc:"Posição da linha no documento (1, 2, …); é o que o cliente envia ao marcar um opcional"`
	Opcional    bool   `json:"opcional" doc:"ORC-03: linha opcional; só é incluída no total quando aceita"`
	Aceito      bool   `json:"aceito" doc:"ORC-03: a linha opcional está aceita (marcada)"`
	Codigo      string `json:"codigo"`
	Nome        string `json:"nome"`
	NCM         string `json:"ncm"`
	Tipo        string `json:"tipo"`
	Detalhes    string `json:"detalhes"`
	Quantidade  string `json:"quantidade"`
	Unidade     string `json:"unidade"`
	ValorUnit   string `json:"valor_unit"`
	Desconto    string `json:"desconto" doc:"Desconto da linha em R$"`
	Subtotal    string `json:"subtotal"`
	GarantiaAte string `json:"garantia_ate" doc:"GAR-01: fim da garantia (AAAA-MM-DD); vazio: sem garantia"`
	Foto        string `json:"foto,omitempty" required:"false" doc:"CRM-G12: foto principal em miniatura (data URI JPEG), apenas no orçamento com «fotos dos produtos» ativado"`
}

// PropostaModelo é o modelo de proposta da empresa (CRM-G12): só vem no orçamento e só o que está ligado.
type PropostaModelo struct {
	Capa       bool   `json:"capa" doc:"Mostra a capa antes dos itens"`
	CapaTitulo string `json:"capa_titulo"`
	CapaTexto  string `json:"capa_texto"`
	Condicoes  string `json:"condicoes" doc:"Texto de condições no fim do documento"`
}

type ParcelaPublica struct {
	Numero         int    `json:"numero"`
	Vencimento     string `json:"vencimento"`
	Valor          string `json:"valor"`
	FormaPagamento string `json:"forma"`
}

type PedidoPublico struct {
	Logo            string                `json:"logo"`
	Empresa         string                `json:"empresa"`
	LojaNome        string                `json:"loja_nome"`
	LojaCNPJ        string                `json:"loja_cnpj"`
	Etapa           string                `json:"etapa" enum:"orcamento,venda"`
	Numero          int64                 `json:"numero"`
	Data            string                `json:"data"`
	Validade        string                `json:"validade"`
	PrazoEntrega    string                `json:"prazo_entrega"`
	AosCuidados     string                `json:"aos_cuidados"`
	ClienteNome     string                `json:"cliente_nome"`
	ClienteDoc      string                `json:"cliente_documento" sensivel:"pessoal"`
	VendedorNome    string                `json:"vendedor_nome"`
	Introducao      string                `json:"introducao"`
	Situacao        *SituacaoPedidoResumo `json:"situacao" doc:"Apenas quando a situação é exibida no link"`
	Itens           []ItemPublico         `json:"itens"`
	TotalProdutos   string                `json:"total_produtos"`
	TotalServicos   string                `json:"total_servicos"`
	Frete           string                `json:"frete"`
	Desconto        string                `json:"desconto"`
	Total           string                `json:"total" doc:"Vazio quando o documento não exibe o total"`
	Condicao        string                `json:"condicao"`
	Parcelas        []ParcelaPublica      `json:"parcelas"`
	EnderecoEntrega *EnderecoEntrega      `json:"endereco_entrega"`
	Transportadora  string                `json:"transportadora"`
	Observacoes     string                `json:"observacoes"`
	CamposExtras    []ExtraImpresso       `json:"campos_extras"`
	Colunas         []string              `json:"colunas" doc:"O que aparece no documento (configuração)"`
	Proposta        *PropostaModelo       `json:"proposta,omitempty" required:"false" doc:"Modelo de proposta da empresa (capa e condições); apenas no orçamento"`
	Assinatura      AssinaturaDoc         `json:"assinatura" doc:"Aceite eletrônico: botão \"Aceitar e assinar\" no link e bloco na impressão"`
}

type ExtraImpresso struct {
	Nome  string `json:"nome"`
	Valor string `json:"valor"`
}

// PedidoPorToken abre o documento pelo link (sem login). O token resolve a empresa.
func (s *Service) PedidoPorToken(ctx context.Context, tok string) (PedidoPublico, error) {
	var tenant, id uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, id FROM app_link_documento('pedidos', $1)`, strings.TrimSpace(tok)).Scan(&tenant, &id)
	})
	if err != nil {
		return PedidoPublico{}, linkpublico.Indisponivel()
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Cliente (link)", Tipo: "cliente", Canal: "link"})
	var out PedidoPublico
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obterPedido(ctx, tx, id, false)
		if err != nil {
			return err
		}
		// LINK-01: o token antigo, ainda em texto, é cifrado no primeiro uso
		if _, err := s.links.Estado(ctx, tx, linkpublico.Pedido, id); err != nil {
			return err
		}
		out, err = s.publico(ctx, tx, p)
		return err
	})
	out.Assinatura = out.Assinatura.paraPublico()
	return out, err
}

// Impressao: os mesmos dados do link, para a tela de impressão (com login).
func (s *Service) Impressao(ctx context.Context, etapa string, id uuid.UUID) (PedidoPublico, error) {
	if err := perms.Require(ctx, perm(etapa, "ver")); err != nil {
		return PedidoPublico{}, err
	}
	if err := perms.ExigirImpressao(ctx, strings.TrimSuffix(perm(etapa, "ver"), ".ver")); err != nil {
		return PedidoPublico{}, err
	}
	var out PedidoPublico
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obterPedido(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if etapa == Orcamento && p.NumeroOrcamento != nil && p.Etapa == Venda {
			// reimprimir a proposta de um orçamento que já virou venda
			p.Etapa = Orcamento
			if p.SituacaoOrcamento != nil {
				p.Situacao = *p.SituacaoOrcamento
			}
		}
		out, err = s.publico(ctx, tx, p)
		if err == nil && acessolog.Ativa(ctx, "vendas") {
			return acessolog.Registrar(ctx, tx, acessolog.EventoAcesso{Tipo: acessolog.EventoImprimir, Dominio: "vendas", EntidadeID: id})
		}
		return err
	})
	return out, err
}

func (s *Service) publico(ctx context.Context, tx pgx.Tx, p Pedido) (PedidoPublico, error) {
	cfg, err := lerConfig(ctx, tx)
	if err != nil {
		return PedidoPublico{}, err
	}
	out := PedidoPublico{Etapa: p.Etapa, Numero: p.Numero(), Validade: p.Validade, PrazoEntrega: p.PrazoEntrega, AosCuidados: p.AosCuidados,
		ClienteNome: p.ClienteNome, ClienteDoc: p.ClienteDocumento, VendedorNome: p.VendedorNome, TotalProdutos: p.TotalProdutos, TotalServicos: p.TotalServicos,
		Frete: p.Frete, Desconto: p.DescontoValor, Condicao: p.Condicao, EnderecoEntrega: p.EnderecoEntrega, Transportadora: p.TransportadoraNome,
		Observacoes: p.Observacoes, Itens: []ItemPublico{}, Parcelas: []ParcelaPublica{}, CamposExtras: []ExtraImpresso{}, Colunas: cfg.ColunasVenda}
	if p.Etapa == Orcamento {
		out.Data, out.Introducao, out.Colunas = p.DataOrcamento, p.Introducao, cfg.ColunasOrcamento
	} else {
		out.Data, out.Validade = p.DataVenda, ""
	}
	if p.ExibirTotal || p.Etapa == Venda {
		out.Total = p.Total
	}
	if p.Situacao.ExibirLink {
		sr := p.Situacao
		out.Situacao = &sr
	}
	var cnpj *string
	if err := tx.QueryRow(ctx, `SELECT t.nome, l.nome, l.cnpj FROM tenants t, lojas l WHERE l.id = $1`, p.LojaID).Scan(&out.Empresa, &out.LojaNome, &cnpj); err != nil {
		return out, err
	}
	out.LojaCNPJ = num.Str(cnpj)
	out.Logo, err = cadastros.LogoNaTransacao(ctx, tx, s.arquivos, p.LojaID)
	if err != nil {
		return out, err
	}
	if out.Assinatura, err = assinaturaDoc(ctx, tx, alvoAssinatura{p.ID, p.Etapa, p.Situacao.ID}, hashPedido(p)); err != nil {
		return out, err
	}
	if p.ConvertidoEm != nil {
		out.Assinatura.PodeAssinar = false
	}
	var fotos []string
	if p.Etapa == Orcamento {
		out.Proposta = modeloProposta(cfg)
		if cfg.PropostaFotos {
			fotos = s.fotosProposta(ctx, tx, p.Itens)
		}
	}
	for i, it := range p.Itens {
		out.Itens = append(out.Itens, ItemPublico{Ordem: i + 1, Opcional: it.Opcional, Aceito: it.Opcional && it.contaNoTotal(), Codigo: it.Codigo, Nome: it.Nome, NCM: it.NCM, Tipo: it.Tipo, Detalhes: it.Detalhes, Quantidade: it.Quantidade,
			Unidade: it.Unidade, ValorUnit: it.ValorUnit, Subtotal: it.Subtotal, Desconto: descontoLinha(it), GarantiaAte: it.GarantiaAte, Foto: fotoDe(fotos, i)})
	}
	for _, pc := range p.Parcelas {
		out.Parcelas = append(out.Parcelas, ParcelaPublica{Numero: pc.Numero, Vencimento: pc.Vencimento, Valor: pc.Valor, FormaPagamento: pc.FormaNome})
	}
	// campos extras que saem na impressão
	ent := p.Etapa
	rows, err := tx.Query(ctx, `SELECT id::text, nome, impressao, tipo FROM campos_extras WHERE entidade = $1 ORDER BY ordem, nome`, ent)
	if err != nil {
		return out, err
	}
	type campo struct{ id, nome, imp, tipo string }
	campos, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (campo, error) {
		var c campo
		return c, r.Scan(&c.id, &c.nome, &c.imp, &c.tipo)
	})
	if err != nil {
		return out, err
	}
	for _, c := range campos {
		valor := p.CamposExtras[c.id]
		// o mesmo texto das planilhas (Sim/Não, número e data em pt-BR); na folha, várias escolhas separadas por vírgula
		v := strings.TrimSpace(cadastros.TextoExtra(cadastros.CampoExtra{Tipo: c.tipo}, valor))
		if l, varias := valor.([]any); varias {
			partes := make([]string, len(l))
			for i, e := range l {
				partes[i] = fmt.Sprint(e)
			}
			v = strings.Join(partes, ", ")
		}
		if c.imp == "nunca" || (c.imp == "preenchido" && v == "") {
			continue
		}
		out.CamposExtras = append(out.CamposExtras, ExtraImpresso{Nome: c.nome, Valor: v})
	}
	return out, nil
}

func fotoDe(fotos []string, i int) string {
	if i < len(fotos) {
		return fotos[i]
	}
	return ""
}

func descontoLinha(it PedidoItem) string {
	q, v, st := num.DecOuZero(it.Quantidade), num.DecOuZero(it.ValorUnit), num.DecOuZero(it.Subtotal)
	d := q.Mul(v).Sub(st)
	if !d.IsPositive() {
		return "0.00"
	}
	return num.S2(d.Round(2))
}

func (s *Service) emailComLogo(ctx context.Context, tx pgx.Tx, loja uuid.UUID, msg mail.Msg) mail.Msg {
	return cadastros.EmailComLogo(ctx, tx, s.arquivos, loja, msg)
}

func comLogo(m mail.Msg) *mail.Msg { return &m }
