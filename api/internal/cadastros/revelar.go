package cadastros

// «Mostrar» um campo mascarado (PERM-17, permissoes-v2.md §13.2): só quem tem o modo «revelar», só uma pessoa logada (chave de API, agente
// e Assistente nunca revelam) e sempre com registro no histórico do cadastro. Sem o registro o valor não sai.

import (
	"context"
	"nitrous/api/internal/platform/acessolog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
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

// RevelacoesPorMinuto é o teto do «Mostrar» por pessoa.
const RevelacoesPorMinuto = 30

// Revelar devolve o valor de um campo mascarado. A permissão de ver o cadastro e o escopo de registro são os do Obter.
func (s *Service) Revelar(ctx context.Context, in RevelarInput) (CampoRevelado, error) {
	if err := perms.Require(ctx, permRevelar); err != nil {
		return CampoRevelado{}, err
	}
	p := authctx.Atual(ctx)
	if p.Tipo != "usuario" || p.Canal == "ia" || p.Canal == "mcp" || acesso.FerramentaDe(ctx) != "" {
		return CampoRevelado{}, apperr.Forbidden("Só uma pessoa logada no sistema pode mostrar um dado protegido.")
	}
	if retry, ok := s.revelacoes.Permitir(p.TenantID.String() + "/" + p.UserID.String()); !ok {
		return CampoRevelado{}, apperr.TooManyRequests("Você mostrou muitos dados protegidos em pouco tempo. Aguarde um minuto.", retry)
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
		if err := acessolog.Registrar(ctx, tx, acessolog.EventoAcesso{Tipo: acessolog.EventoRevelar, Dominio: in.Recurso, EntidadeID: in.ID, Classes: []string{string(classe)}}); err != nil {
			return err
		}
		return audit.Log(ctx, tx, in.Recurso, in.ID, "campo_revelado", map[string]any{"campo": in.Campo, "classe": classe})
	})
	if err != nil {
		return CampoRevelado{}, err
	}
	return CampoRevelado{Campo: in.Campo, Valor: valor}, nil
}

// semDestinoDoExtrato tira do histórico o e-mail para onde o extrato foi (e o erro do envio, que o cita) de quem não vê o contato.
func semDestinoDoExtrato(ctx context.Context, evs []audit.Evento) []audit.Evento {
	if !acesso.Restrito(ctx, acesso.ClasseContato) {
		return evs
	}
	for i := range evs {
		if strings.HasPrefix(evs[i].Acao, "extrato_") {
			evs[i] = audit.SemCampos(evs[i:i+1], []string{"para", "erro"})[0]
		}
	}
	return evs
}
