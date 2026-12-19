package cadastros

// «Mostrar» um campo mascarado (PERM-17, permissoes-v2.md §13.2): só quem tem o modo «revelar», só uma pessoa logada (chave de API, agente
// e Assistente nunca revelam) e sempre com registro no histórico do cadastro. Sem o registro o valor não sai.

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

// RevelarInput pede o valor inteiro de um campo de um cadastro.
type RevelarInput struct {
	Recurso string    `json:"recurso" enum:"cliente,fornecedor,transportadora,funcionario"`
	ID      uuid.UUID `json:"id" format:"uuid"`
	Campo   string    `json:"campo" maxLength:"60" doc:"Nome do campo na resposta, ex.: documento, telefone, enderecos.0.logradouro, contatos.0.valor"`
}

// CampoRevelado é o valor inteiro de um campo.
type CampoRevelado struct {
	Campo string `json:"campo"`
	Valor string `json:"valor"`
}

// permRevelar são as permissões de ver de cada cadastro: a rota exige uma delas e o Obter, a do cadastro pedido.
const permRevelar = "cadastros.clientes.ver|cadastros.fornecedores.ver|cadastros.transportadoras.ver|cadastros.funcionarios.ver"

func (s *Service) registrarRevelar(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "revelar-campo-sensivel", Method: http.MethodPost, Path: "/acesso/revelar", Summary: "Mostrar um campo mascarado de um cadastro (com registro)", Tags: []string{"Cadastros: privacidade"}, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, permRevelar),
		Description: "Só para quem tem o modo «revelar» na classe do campo, e só pela pessoa logada (chave de API e agente recebem 403). O acesso fica no histórico do cadastro."},
		func(ctx context.Context, in *struct{ Body RevelarInput }) (*struct{ Body CampoRevelado }, error) {
			v, err := s.Revelar(ctx, in.Body)
			return &struct{ Body CampoRevelado }{v}, httpapi.Err(ctx, err)
		})
}

// Revelar devolve o valor de um campo mascarado. A permissão de ver o cadastro e o escopo de registro são os do Obter.
func (s *Service) Revelar(ctx context.Context, in RevelarInput) (CampoRevelado, error) {
	if err := perms.Require(ctx, permRevelar); err != nil {
		return CampoRevelado{}, err
	}
	p := authctx.Atual(ctx)
	if p.Tipo != "usuario" || p.Canal == "ia" || p.Canal == "mcp" || acesso.FerramentaDe(ctx) != "" {
		return CampoRevelado{}, apperr.Forbidden("Só uma pessoa logada no sistema pode mostrar um dado protegido.")
	}
	var registro any
	var err error
	switch in.Recurso {
	case "funcionario":
		registro, err = s.ObterFuncionario(ctx, in.ID)
	case string(Cliente), string(Fornecedor), string(Transportadora):
		registro, err = s.Obter(ctx, Papel(in.Recurso), in.ID)
	default:
		return CampoRevelado{}, apperr.Invalid(map[string]string{"recurso": "Escolha cliente, fornecedor, transportadora ou funcionário."})
	}
	if err != nil {
		return CampoRevelado{}, err
	}
	valor, classe, ok := acesso.CampoNoCaminho(registro, in.Campo)
	if !ok {
		return CampoRevelado{}, apperr.Invalid(map[string]string{"campo": "Este campo não existe ou não é protegido."})
	}
	switch acesso.ModoCampo(ctx, classe) {
	case acesso.CampoVer, acesso.CampoRevelar:
	default:
		return CampoRevelado{}, apperr.Forbidden("O seu acesso não permite mostrar este dado.")
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, in.Recurso, in.ID, "campo_revelado", map[string]any{"campo": in.Campo, "classe": classe})
	})
	if err != nil {
		return CampoRevelado{}, err
	}
	return CampoRevelado{Campo: in.Campo, Valor: valor}, nil
}
