// Package vendas implementa o módulo Vendas: orçamentos e vendas são o MESMO documento (pedido),
// em etapas diferentes. "Gerar venda" converte o próprio pedido (mantém o número de orçamento,
// ganha o de venda, o link do cliente e o histórico). HTTP e MCP usam este mesmo service.
package vendas

import (
	"context"
	"encoding/json"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/retomada"
)

type Service struct {
	Aprovacoes   *aprovacao.Service
	arquivos     storage.Storage
	db           *db.DB
	mail         mail.Sender
	appURL       string
	notaServico  NotaServicoAutomacao // automação "Nota de serviço" das situações (Fiscal); opcional
	notas        EmissorDeNotas       // nil: a automação «Nota de produtos» das situações fica desligada
	gerenteErros *limite.Limitador    // erros de código de gerente por usuário (gerente.go); só vale com as aprovações v2 desligadas
	mensagens    *mensageria.Service  // V-04/CH: fila de WhatsApp (nil = sem mensageria); o envio manual do PDF usa sempre
	autoSituacao bool                 // V-04: a automação de WhatsApp das situações (NITROUS_MENSAGERIA_SITUACAO; desligada por padrão)
	fin          *financeiro.Service  // COMIS-01: cria e cancela a conta a pagar do fechamento de comissões; nil = fechar fica indisponível
	links        *linkpublico.Motor   // LINK-01: validade, cancelamento e token cifrado do link do pedido
}

// ComLinks liga o motor dos links públicos (LINK-01).
func (s *Service) ComLinks(m *linkpublico.Motor) { s.links = m }

func NewService(d *db.DB, m mail.Sender, appURL string) *Service {
	return &Service{Aprovacoes: aprovacao.NewService(d), db: d, mail: m, appURL: strings.TrimRight(appURL, "/"), gerenteErros: novoLimiteGerente()}
}

const (
	Orcamento = "orcamento"
	Venda     = "venda"
)

// permissão por etapa: vendas.orcamentos.* ou vendas.vendas.*
func perm(etapa, acao string) string {
	if etapa == Orcamento {
		return "vendas.orcamentos." + acao
	}
	return "vendas.vendas." + acao
}

func nomeEtapa(etapa string) string {
	if etapa == Orcamento {
		return "orçamento"
	}
	return "venda"
}

func (s *Service) link(token string) string { return s.appURL + "/p/" + token }

// preencherLink abre o token cifrado do pedido e monta o endereço; o link cancelado fica vazio.
func (s *Service) preencherLink(ctx context.Context, p *Pedido) {
	if p.Token == "" {
		p.Token = s.links.Abrir(ctx, p.linkLinha, p.linkCifrado)
	}
	p.Link = ""
	if p.Token != "" {
		p.Link = s.link(p.Token)
	}
}

// podeVerAux: quem faz orçamento ou venda precisa enxergar situações, canais e formas de pagamento.
func podeVerAux(ctx context.Context) error {
	return perms.Require(ctx, "vendas.orcamentos.ver|vendas.vendas.ver|vendas.auxiliares.ver")
}

// Entidades que só vendas confere (DUP-67: as consultas moram no catálogo de platform/db).
var (
	campanhasROI = db.RegistrarEntidade("vendas.campanhas_roi", "roi_campanhas", "ativo")
)

// entidades traduz o tipo que os chamadores passam para o catálogo de db.ConferirIds.
var entidades = db.Tipos{
	"lojas": db.Lojas, "clientes": db.Clientes, "transportadoras": db.Transportadoras, "funcionarios": db.Funcionarios,
	"canais": db.CanaisVenda, "centros_custo": db.CentrosCusto, "formas": db.FormasPagamento, "tabelas": db.TabelasPreco,
	"grupos_produtos": db.GruposProdutos, "itens": db.Itens, "campanhas_roi": campanhasROI, "motivos_perda": db.MotivosPerda,
}

// confere verifica (com RLS ativo) se os ids existem na empresa atual.
func confere(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, tipo string, ids ...uuid.UUID) error {
	return entidades.Conferir(ctx, tx, f, campo, tipo, db.MsgRegistroInexistente, ids...)
}

// ---------- Configurações ----------

var colunasValidas = map[string]bool{"numero_item": true, "codigo": true, "unidade": true, "imagem": true, "descricao": true, "ncm": true,
	"valor_unitario": true, "subtotal": true, "descricao_servico": true, "imagem_servico": true, "anexos": true, "imagem_anexo": true}

// ConfigVendasBase reúne os campos comuns à resposta (ConfigVendas) e ao corpo do PUT (ConfigVendasEntrada).
type ConfigVendasBase struct {
	AtualizadoEm       *time.Time `json:"atualizado_em,omitempty" readOnly:"true" jsonschema:"data da última alteração (só leitura; ignorada ao gravar)"`
	VenderSemEstoque   bool       `json:"vender_sem_estoque" doc:"Desativado, o sistema bloqueia a venda sem saldo (é a mesma regra de 'estoque negativo' do Estoque)"`
	VenderSemPagamento bool       `json:"vender_sem_pagamento" doc:"Permite salvar a venda sem informar o pagamento"`
	TextoIntroducao    string     `json:"texto_introducao" doc:"Abertura de todo orçamento novo"`
	TextoObsOrcamento  string     `json:"texto_obs_orcamento" doc:"Fechamento (observações) de todo orçamento novo"`
	TextoObsVenda      string     `json:"texto_obs_venda" doc:"Observações externas de toda venda nova"`
	FormatoA4          string     `json:"formato_a4" enum:"pdf,html" jsonschema:"Formato do impresso A4. Valores: pdf, html"`
	FonteA4            int        `json:"fonte_a4" minimum:"6" maximum:"16" jsonschema:"tamanho da fonte do impresso A4, de 6 a 15 (16 continua aceito para quem já o utilizava)"`
	FonteCupom         int        `json:"fonte_cupom" minimum:"6" maximum:"15" jsonschema:"tamanho da fonte do cupom, de 6 a 15"`
	CupomPresente      bool       `json:"cupom_presente" jsonschema:"true imprime o cupom de presente"`
	ColunasOrcamento   []string   `json:"colunas_orcamento" maxItems:"100" doc:"Campos impressos no orçamento: numero_item, codigo, unidade, imagem, descricao, ncm, valor_unitario, subtotal, descricao_servico, imagem_servico, anexos, imagem_anexo"`
	ColunasVenda       []string   `json:"colunas_venda" maxItems:"100" doc:"Campos impressos na venda (mesmas opções)"`
	TextoCupom         string     `json:"texto_cupom" maxLength:"500" doc:"Texto no final do cupom (cada linha é uma linha). Vazio: OBRIGADO E VOLTE SEMPRE!"`
	ValidadeDias       int        `json:"validade_dias,omitempty" required:"false" minimum:"0" maximum:"365" doc:"OE-04: validade padrão do orçamento novo, em dias a partir da data do orçamento. 0 (padrão) não preenche"`
	PropostaCapa       bool       `json:"proposta_capa,omitempty" required:"false" doc:"CRM-G12: o orçamento inclui uma capa (logomarca, título, texto e dados do cliente) antes dos itens"`
	PropostaCapaTitulo string     `json:"proposta_capa_titulo,omitempty" required:"false" maxLength:"80" doc:"Título da capa; vazio: «Proposta comercial»"`
	PropostaCapaTexto  string     `json:"proposta_capa_texto,omitempty" required:"false" maxLength:"500" doc:"Texto curto sob o título da capa"`
	PropostaFotos      bool       `json:"proposta_fotos,omitempty" required:"false" doc:"CRM-G12: mostra a foto principal de cada produto e serviço nos itens do orçamento (link, A4 e PDF)"`
	PropostaCondicoes  string     `json:"proposta_condicoes,omitempty" required:"false" maxLength:"3000" doc:"Texto de condições comerciais impresso no fim de todo orçamento (validade, garantia, entrega…)"`
	PedidoParadoDias   *int       `json:"pedido_parado_dias,omitempty" required:"false" minimum:"0" maximum:"90" doc:"NOT-02: depois de quantos dias uma venda aprovada, ainda sem lançar o financeiro, gera aviso no sino (para quem ativou «Venda aprovada parada»). Padrão 3; 0 desativa"`
	AbaixoCusto        string     `json:"abaixo_custo,omitempty" required:"false" enum:"nao,avisar,bloquear," doc:"OE-03: venda com preço abaixo do custo. nao (padrão) = comportamento original; avisar = salva e avisa; bloquear = só com a permissão vendas.vendas.abaixo_custo ou o código de gerente"`
	ValeValidadeDias   int        `json:"vale_validade_dias,omitempty" required:"false" minimum:"0" maximum:"3650" doc:"VALE-03: prazo padrão do vale-compra novo (avulso ou de devolução), em dias a partir da emissão. 0 (padrão) = o vale não vence"`
}

// ConfigVendas é a resposta: os campos retomar_* sempre vêm preenchidos.
type ConfigVendas struct {
	ConfigVendasBase
	RetomarAtivo        bool `json:"retomar_ativo" doc:"ORC-02: avisa o vendedor (Agenda e sino) do orçamento aberto sem resposta ou perto da validade. Desativado por padrão; nada é enviado ao cliente"`
	RetomarDias         int  `json:"retomar_dias_sem_resposta" minimum:"1" maximum:"90" doc:"ORC-02: dias sem movimento para o orçamento entrar na lista de retomar (padrão 7)"`
	RetomarAntecedencia int  `json:"retomar_antecedencia_dias" minimum:"0" maximum:"30" doc:"ORC-02: quantos dias antes da validade o orçamento entra na lista (padrão 2)"`
}

// ConfigVendasEntrada é o corpo do PUT (API-02): os campos retomar_* são opcionais; ausentes, mantêm o valor gravado.
// Um cliente com o corpo anterior ao ORC-02 (API, MCP, aba antiga) continua gravando sem receber 422.
type ConfigVendasEntrada struct {
	ConfigVendasBase
	RetomarAtivo        *bool `json:"retomar_ativo,omitempty" required:"false" doc:"ORC-02: avisa o vendedor (Agenda e sino) do orçamento aberto sem resposta ou perto da validade. Ausente: mantém o valor atual"`
	RetomarDias         *int  `json:"retomar_dias_sem_resposta,omitempty" required:"false" minimum:"1" maximum:"90" doc:"ORC-02: dias sem movimento para o orçamento entrar na lista de retomar. Ausente: mantém o valor atual"`
	RetomarAntecedencia *int  `json:"retomar_antecedencia_dias,omitempty" required:"false" minimum:"0" maximum:"30" doc:"ORC-02: quantos dias antes da validade o orçamento entra na lista. Ausente: mantém o valor atual"`
}

func configPadrao() ConfigVendas {
	padrao := []string{"numero_item", "unidade", "valor_unitario", "subtotal", "anexos"}
	dias := 3
	return ConfigVendas{RetomarDias: retomada.DiasPadrao, RetomarAntecedencia: retomada.AntecedenciaPadrao, ConfigVendasBase: ConfigVendasBase{PedidoParadoDias: &dias, VenderSemEstoque: true, VenderSemPagamento: true, AbaixoCusto: "nao", FormatoA4: "pdf", FonteA4: 12, FonteCupom: 10,
		ColunasOrcamento: padrao, ColunasVenda: append([]string{}, padrao...)}}
}

// lerConfig é a leitura dos fluxos de venda e nota: config ilegível no banco falha a operação.
func lerConfig(ctx context.Context, tx pgx.Tx) (ConfigVendas, error) {
	return lerConfigCom(ctx, tx, true)
}

// lerConfigCom: com estrita falsa (GET /vendas-config), config ilegível vai para o log e a tela abre com o padrão, para a pessoa
// poder salvar de novo.
func lerConfigCom(ctx context.Context, tx pgx.Tx, estrita bool) (ConfigVendas, error) {
	c := configPadrao()
	var raw []byte
	// Vendas e Estoque compartilham a regra de estoque negativo e a versão dela.
	var neg *bool
	var atual time.Time
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT config FROM vendas_config), '{}'::jsonb),
		(SELECT (config->>'estoque_negativo')::boolean FROM estoque_config),
		coalesce((SELECT updated_at FROM estoque_config), 'epoch')`).Scan(&raw, &neg, &atual)
	if err != nil {
		return c, err
	}
	if err := db.LerConfigJSON(ctx, raw, &c, configPadrao, "vendas_config.config", estrita); err != nil {
		return c, err
	}
	c.AtualizadoEm = &atual
	c.VenderSemEstoque = neg == nil || *neg
	if c.ColunasOrcamento == nil {
		c.ColunasOrcamento = []string{}
	}
	if c.ColunasVenda == nil {
		c.ColunasVenda = []string{}
	}
	return c, nil
}

func (s *Service) ObterConfig(ctx context.Context) (ConfigVendas, error) {
	if err := podeVerAux(ctx); err != nil {
		return ConfigVendas{}, err
	}
	var c ConfigVendas
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { c, err = lerConfigCom(ctx, tx, false); return })
	return c, err
}

func filtraColunas(xs []string) []string {
	out := []string{}
	for _, x := range xs {
		if colunasValidas[x] {
			out = append(out, x)
		}
	}
	return out
}

func (s *Service) SalvarConfig(ctx context.Context, in ConfigVendasEntrada, versao *time.Time) (ConfigVendas, error) {
	if err := perms.Require(ctx, "vendas.auxiliares.editar"); err != nil {
		return ConfigVendas{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "colunas_orcamento", len(in.ColunasOrcamento), texto.MaxColunas, "A lista de colunas do orçamento") ||
		!texto.CabeLista(f, "colunas_venda", len(in.ColunasVenda), texto.MaxColunas, "A lista de colunas da venda") {
		return ConfigVendas{}, f.Err()
	}
	c := ConfigVendas{ConfigVendasBase: in.ConfigVendasBase}
	c.ColunasOrcamento, c.ColunasVenda = filtraColunas(c.ColunasOrcamento), filtraColunas(c.ColunasVenda)
	c.PropostaCapaTitulo, c.PropostaCapaTexto, c.PropostaCondicoes = strings.TrimSpace(c.PropostaCapaTitulo), strings.TrimSpace(c.PropostaCapaTexto), strings.TrimSpace(c.PropostaCondicoes)
	if c.FormatoA4 == "" {
		c.FormatoA4 = "pdf"
	}
	if c.AbaixoCusto == "" {
		c.AbaixoCusto = "nao"
	}
	if c.ValeValidadeDias < 0 || c.ValeValidadeDias > 3650 {
		f := apperr.Fields{}
		f.Add("vale_validade_dias", "Informe de 1 a 3650 dias (0 = o vale não vence).")
		return ConfigVendas{}, f.Err()
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT v.config, e.config ->> 'estoque_negativo' AS estoque_negativo FROM vendas_config v, estoque_config e`)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "vendas_config", authctx.Atual(ctx).TenantID, "alterada", nil)
			}
		}()
		if err := edicao.TravarColecao(ctx, tx, "estoque_config"); err != nil {
			return err
		}
		if err := edicao.ConferirLinha(ctx, tx, versao, "Configuração", `SELECT coalesce((SELECT updated_at FROM estoque_config), 'epoch')`); err != nil {
			return err
		}
		// API-02: retomar_* ausentes no corpo mantêm o valor gravado (ou o padrão, se nunca gravado); fora da faixa, o padrão
		atual, err := lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		c.RetomarAtivo, c.RetomarDias, c.RetomarAntecedencia = atual.RetomarAtivo, atual.RetomarDias, atual.RetomarAntecedencia
		if in.PedidoParadoDias == nil { // NOT-02: ausente mantém o prazo gravado (ou o padrão)
			c.PedidoParadoDias = atual.PedidoParadoDias
		}
		if in.RetomarAtivo != nil {
			c.RetomarAtivo = *in.RetomarAtivo
		}
		if in.RetomarDias != nil {
			c.RetomarDias = *in.RetomarDias
		}
		if in.RetomarAntecedencia != nil {
			c.RetomarAntecedencia = *in.RetomarAntecedencia
		}
		if c.RetomarDias < 1 || c.RetomarDias > 90 {
			c.RetomarDias = retomada.DiasPadrao
		}
		if c.RetomarAntecedencia < 0 || c.RetomarAntecedencia > 30 {
			c.RetomarAntecedencia = retomada.AntecedenciaPadrao
		}
		c.AtualizadoEm = nil
		raw, _ := json.Marshal(c)
		if _, err := tx.Exec(ctx, `INSERT INTO vendas_config (tenant_id, config) VALUES (app_tenant(), $1)
			ON CONFLICT (tenant_id) DO UPDATE SET config = EXCLUDED.config, updated_at = now()`, raw); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO estoque_config (tenant_id, config, updated_at) VALUES (app_tenant(), jsonb_build_object('estoque_negativo', $1::boolean), clock_timestamp())
			ON CONFLICT (tenant_id) DO UPDATE SET config = estoque_config.config || jsonb_build_object('estoque_negativo', $1::boolean),
			updated_at = greatest(clock_timestamp(), estoque_config.updated_at + interval '1 microsecond')
			RETURNING updated_at`, c.VenderSemEstoque).Scan(&c.AtualizadoEm)
	})
	return c, err
}

// ---------- Numeração por loja ----------

type NumeracaoVendas struct {
	edicao.Precondicao
	AtualizadoEm time.Time `json:"atualizado_em,omitempty" required:"false" readOnly:"true"`
	Orcamentos   int64     `json:"orcamentos" minimum:"0"`
	Vendas       int64     `json:"vendas" minimum:"0"`
}

func chave(etapa string, loja uuid.UUID) string { return etapa + ":" + loja.String() }

func colNumero(etapa string) string {
	if etapa == Orcamento {
		return "numero_orcamento"
	}
	return "numero_venda"
}

var tiposNumeracao = []numeracao.Tipo{numeracao.Orcamento, numeracao.Venda}

func (s *Service) ObterNumeracao(ctx context.Context) (NumeracaoVendas, error) {
	if err := podeVerAux(ctx); err != nil {
		return NumeracaoVendas{}, err
	}
	loja := authctx.Atual(ctx).LojaID
	var n NumeracaoVendas
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		if err := numeracao.VersaoEdicao(ctx, tx, loja, tiposNumeracao, &n.AtualizadoEm); err != nil {
			return err
		}
		for et, dst := range map[string]*int64{Orcamento: &n.Orcamentos, Venda: &n.Vendas} {
			v, err := numeracao.Ultimo(ctx, tx, numeracao.Tipo(et), loja)
			if err != nil {
				return err
			}
			*dst = v
		}
		return nil
	})
	return n, err
}

func (s *Service) SalvarNumeracao(ctx context.Context, n NumeracaoVendas) (NumeracaoVendas, error) {
	if err := perms.Require(ctx, "vendas.auxiliares.editar"); err != nil {
		return NumeracaoVendas{}, err
	}
	loja := authctx.Atual(ctx).LojaID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := numeracao.ConferirEdicao(ctx, tx, loja, tiposNumeracao, nil, n.Versao, &n.AtualizadoEm); err != nil {
			return err
		}
		n.Versao = nil
		f := apperr.Fields{}
		for _, et := range []string{Orcamento, Venda} {
			v := map[string]int64{Orcamento: n.Orcamentos, Venda: n.Vendas}[et]
			msg, err := numeracao.Definir(ctx, tx, numeracao.Tipo(et), loja, v)
			if err != nil {
				return err
			}
			if msg != "" {
				f.Add(map[string]string{Orcamento: "orcamentos", Venda: "vendas"}[et], msg)
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		return numeracao.VersaoEdicao(ctx, tx, loja, tiposNumeracao, &n.AtualizadoEm)
	})
	return n, err
}

// numeroPara devolve o número do documento: o informado (se livre) ou o próximo da numeração da loja.
func numeroPara(ctx context.Context, tx pgx.Tx, etapa string, loja, id uuid.UUID, informado *int64) (int64, error) {
	if informado != nil && *informado > 0 {
		return numeracao.ReservarManual(ctx, tx, numeracao.Tipo(etapa), loja, *informado, id)
	}
	return numeracao.Proximo(ctx, tx, numeracao.Tipo(etapa), loja)
}

func (s *Service) ComArquivos(st storage.Storage) { s.arquivos = st }
