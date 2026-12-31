package mcpserver

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/prospeccao"
)

type ListarProspeccoesIn struct {
	SemTelefone   bool     `json:"sem_telefone,omitempty" jsonschema:"apenas as que ainda não têm telefone"`
	NuncaVisitado bool     `json:"nunca_visitado,omitempty" jsonschema:"apenas as que nenhum vendedor visitou"`
	SemDono       bool     `json:"sem_dono,omitempty" jsonschema:"apenas as não encaminhadas a um vendedor"`
	Minhas        bool     `json:"minhas,omitempty" jsonschema:"apenas as encaminhadas ao dono da chave"`
	Bairro        string   `json:"bairro,omitempty" jsonschema:"bairro exato"`
	Origem        string   `json:"origem,omitempty" jsonschema:"apenas as fichas dessa origem: campo, formulario, whatsapp, planilha ou api (CRM-G10)"`
	Page          int      `json:"page,omitempty" jsonschema:"página, a partir de 1"`
	Campo         []string `json:"campo,omitempty" maxItems:"20" jsonschema:"filtro por campo personalizado filtrável, «id_do_campo:valor» (veja listar_campos_extras)"`
}

type ProspeccaoMCP struct {
	ID           uuid.UUID      `json:"id"`
	Nome         string         `json:"nome"`
	Porte        string         `json:"porte"`
	Visitada     bool           `json:"visitada"`
	Origem       string         `json:"origem" jsonschema:"de onde a ficha veio: campo, formulario, whatsapp, planilha ou api"`
	CamposExtras map[string]any `json:"campos_extras"`
}

// CriarLeadIn é o pedido de criar_lead (mesmo corpo de POST /campo/prospeccoes/leads).
type CriarLeadIn struct {
	Nome     string `json:"nome" jsonschema:"nome da pessoa ou da empresa"`
	Telefone string `json:"telefone,omitempty" jsonschema:"telefone ou WhatsApp com DDD (informe este ou o e-mail)"`
	Email    string `json:"email,omitempty" jsonschema:"e-mail (informe este ou o telefone)"`
	Cidade   string `json:"cidade,omitempty" jsonschema:"cidade: com a UF decide o vendedor pela região da carteira"`
	UF       string `json:"uf,omitempty" jsonschema:"sigla da UF, como BA"`
	Bairro   string `json:"bairro,omitempty" jsonschema:"bairro do lead"`
	Mensagem string `json:"mensagem,omitempty" jsonschema:"recado ou interesse (até 1000 caracteres)"`
}

type SituacaoProspeccaoMCPIn struct {
	ID   string `json:"id" jsonschema:"id (uuid) da prospecção"`
	Acao string `json:"acao" jsonschema:"visita ou sem_interesse"`
}

// ProspeccaoDetalheMCP é a ficha sem telefone, endereço, localização e foto: o mesmo recorte da lista.
type ProspeccaoDetalheMCP struct {
	ProspeccaoMCP
	Ramo         string                `json:"ramo"`
	Bairro       string                `json:"bairro"`
	Loja         string                `json:"loja"`
	Vendedor     string                `json:"vendedor"`
	ClienteID    *uuid.UUID            `json:"cliente_id"`
	SemInteresse bool                  `json:"sem_interesse"`
	VisitadoEm   *time.Time            `json:"visitado_em"`
	CriadoEm     time.Time             `json:"criado_em"`
	Historico    []ProspeccaoEventoMCP `json:"historico"`
}

type ProspeccaoEventoMCP struct {
	Tipo string    `json:"tipo" jsonschema:"criada, visita, sem_interesse, reaberta, encaminhada ou convertida"`
	Em   time.Time `json:"em"`
}

type VerProspeccaoIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da prospecção, como em listar_prospeccoes"`
}

type ProspeccoesProximasIn struct {
	Lat float64 `json:"lat" jsonschema:"latitude do ponto, em graus decimais (-90 a 90)"`
	Lng float64 `json:"lng" jsonschema:"longitude do ponto, em graus decimais (-180 a 180)"`
}

type ProspeccoesProximasOut struct {
	Itens []ProspeccaoMCP `json:"itens" jsonschema:"prospecções a até 50 m do ponto"`
}

type ConverterProspeccaoIn struct {
	ID      string                `json:"id" jsonschema:"id (uuid) da prospecção a converter"`
	Cliente cadastros.PessoaInput `json:"cliente" jsonschema:"cadastro do cliente (mesmo formato de criar_cliente); a carteira é do vendedor da prospecção"`
}

func prospeccaoMCP(v prospeccao.Prospeccao) ProspeccaoMCP {
	return ProspeccaoMCP{v.ID, v.Nome, v.Porte, v.VisitadoEm != nil, v.Origem, v.CamposExtras}
}

func addProspeccao(b *builder, d Deps) {
	b.em(acesso.IACRM)
	def(b, &mcp.Tool{Name: "listar_prospeccoes", Description: "Lista prospecções ativas das lojas da empresa, sem telefone, localização ou foto. Exige prospeccao.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarProspeccoesIn) (httpapi.Page[ProspeccaoMCP], error) {
			p, err := d.Prospeccao.Listar(ctx, prospeccao.FiltroProspeccao{ListParams: httpapi.ListParams{Page: in.Page}, SemTelefone: in.SemTelefone, NuncaVisitado: in.NuncaVisitado, SemDono: in.SemDono, Minhas: in.Minhas, Bairro: in.Bairro, Origem: in.Origem, Campo: in.Campo})
			out := httpapi.Page[ProspeccaoMCP]{Items: make([]ProspeccaoMCP, 0, len(p.Items)), Total: p.Total, Page: p.Page, PerPage: p.PerPage}
			for _, v := range p.Items {
				out.Items = append(out.Items, prospeccaoMCP(v))
			}
			return out, err
		})
	def(b, &mcp.Tool{Name: "atualizar_situacao_prospeccao", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Registra uma visita ou marca uma prospecção sem interesse. Exige prospeccao.editar."},
		func(ctx context.Context, in SituacaoProspeccaoMCPIn) (struct{}, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return struct{}{}, err
			}
			return struct{}{}, d.Prospeccao.AtualizarSituacao(ctx, id, in.Acao)
		})
	def(b, &mcp.Tool{Name: "ver_prospeccao", Description: "Mostra a ficha de uma prospecção e o histórico de eventos (tipo e data, sem os recados, que são texto livre), sem telefone, endereço, localização e foto. Exige prospeccao.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in VerProspeccaoIn) (ProspeccaoDetalheMCP, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ProspeccaoDetalheMCP{}, err
			}
			v, err := d.Prospeccao.Detalhe(ctx, id)
			if err != nil {
				return ProspeccaoDetalheMCP{}, err
			}
			out := ProspeccaoDetalheMCP{ProspeccaoMCP: prospeccaoMCP(v.Prospeccao), Ramo: v.Ramo, Bairro: v.Bairro, Loja: v.Loja, Vendedor: v.Vendedor,
				ClienteID: v.ClienteID, SemInteresse: v.SemInteresse, VisitadoEm: v.VisitadoEm, CriadoEm: v.CriadoEm, Historico: make([]ProspeccaoEventoMCP, 0, len(v.Historico))}
			for _, e := range v.Historico {
				out.Historico = append(out.Historico, ProspeccaoEventoMCP{e.Tipo, e.Em})
			}
			return out, nil
		})
	def(b, &mcp.Tool{Name: "prospeccoes_proximas", Description: "Confere se já existe prospecção a até 50 m de um ponto (evita cadastro duplicado), sem telefone, endereço, localização e foto. Exige prospeccao.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ProspeccoesProximasIn) (ProspeccoesProximasOut, error) {
			ps, err := d.Prospeccao.Proximas(ctx, in.Lat, in.Lng)
			out := ProspeccoesProximasOut{Itens: make([]ProspeccaoMCP, 0, len(ps))}
			for _, v := range ps {
				out.Itens = append(out.Itens, prospeccaoMCP(v))
			}
			return out, err
		})
	def(b, &mcp.Tool{Name: "converter_prospeccao_em_cliente", Annotations: escrita, Description: "Cria um cliente na carteira do vendedor da prospecção e vincula os dois (repetir devolve o mesmo cliente). Devolve o cadastro criado, com os dados de contato que você enviou. Prospecção sem interesse precisa ser reaberta por uma pessoa antes. Exige prospeccao.editar e as permissões de criar e ver clientes."},
		func(ctx context.Context, in ConverterProspeccaoIn) (cadastros.Pessoa, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return cadastros.Pessoa{}, err
			}
			return d.Prospeccao.Converter(ctx, id, in.Cliente)
		})
	def(b, &mcp.Tool{Name: "obter_config_leads", Description: "Mostra como a empresa recebe leads: a loja que os recebe, se o formulário público e o contato novo no WhatsApp estão ativados, e os campos do formulário. Nunca exibe o endereço do formulário. Exige prospeccao.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (prospeccao.ConfigLeads, error) {
			return d.Prospeccao.ConfigLeads(ctx)
		})
	def(b, &mcp.Tool{Name: "criar_lead", Annotations: escrita, Description: "Registra um lead (a mesma ficha da prospecção, sem foto nem ponto no mapa) na loja da chave. Com cidade e UF, vai para o vendedor da região da carteira; sem região correspondente, fica sem responsável. Telefone ou e-mail que já existem não duplicam a ficha: os dados novos são incluídos nela. Devolve o id, se a ficha é nova, se já é cliente e o vendedor. Exige prospeccao.editar."},
		func(ctx context.Context, in CriarLeadIn) (prospeccao.ResultadoLead, error) {
			return d.Prospeccao.CriarLead(ctx, prospeccao.LeadInput{Nome: in.Nome, Telefone: in.Telefone, Email: in.Email, Cidade: in.Cidade, UF: in.UF, Bairro: in.Bairro, Mensagem: in.Mensagem})
		})
}
