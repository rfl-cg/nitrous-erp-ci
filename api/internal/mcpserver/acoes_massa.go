package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/vendas"
)

// MCP-30: ações em massa para agentes. As três ferramentas chamam os mesmos métodos do service que as rotas
// `…/acoes-em-massa` e `/orcamentos/agrupar` (itens.EmMassaIDs, cadastros.EmMassaIDs, vendas.Agrupar): mesmas permissões e regras.
// «Zerar estoque» não ganha ferramenta (zera a loja inteira; fica só na tela, com confirmação; veja PENDENCIAS.md).

// maxIDsAcaoEmMassa: o HTTP aceita 1000, mas o agente erra mais em lote grande; por isso o limite aqui é menor.
const maxIDsAcaoEmMassa = 200

// riscoPorArgs deixa o risco do pedido depender dos argumentos (o catálogo traz o risco-base da ferramenta).
// validacaoExtra recusa antes de abrir o pedido de aprovação o que a ferramenta recusaria de qualquer jeito.
var (
	riscoPorArgs   = map[string]func(json.RawMessage) string{}
	validacaoExtra = map[string]func(json.RawMessage) error{}
	// excluirSoPelaFila: a ação «excluir» dessas ferramentas sempre espera uma pessoa, mesmo com a classe em «liberar» (MCP-56: itens.produtos.excluir e
	// itens.servicos.excluir entraram em mcp:write; sem esta trava a exclusão em massa de itens rodaria direto, ao contrário de excluir_produto e excluir_servico).
	excluirSoPelaFila = map[string]bool{"acao_em_massa_produtos": true, "acao_em_massa_servicos": true}
)

func init() {
	// Risco-base e classe vêm daqui, não do escritas.go: o catálogo de lá é um mapa preenchido por init, e o teste TestEscritasCatalogadas confere as duas pontas.
	catalogoEscritas["acao_em_massa_produtos"] = aprovacaomcp.Escrita{Nome: "acao_em_massa_produtos", Classe: "cadastros", Risco: aprovacaomcp.RiscoMedio,
		Titulo: "Ativar, inativar, alterar grupo, ajustar ou excluir vários produtos"}
	// MCP-56: a mesma ação em massa dos serviços (ativar, inativar, trocar grupo ou excluir; o ajuste de campos fiscais é só de produto).
	catalogoEscritas["acao_em_massa_servicos"] = aprovacaomcp.Escrita{Nome: "acao_em_massa_servicos", Classe: "cadastros", Risco: aprovacaomcp.RiscoMedio,
		Titulo: "Ativar, inativar, alterar grupo ou excluir vários serviços"}
	catalogoEscritas["acao_em_massa_cadastros"] = aprovacaomcp.Escrita{Nome: "acao_em_massa_cadastros", Classe: "cadastros", Risco: aprovacaomcp.RiscoMedio,
		Titulo: "Ativar, inativar, alterar vendedor ou excluir vários clientes, fornecedores ou transportadoras"}
	catalogoEscritas["agrupar_orcamentos"] = aprovacaomcp.Escrita{Nome: "agrupar_orcamentos", Classe: "vendas_compras", Risco: aprovacaomcp.RiscoMedio,
		Titulo: "Agrupar orçamentos do mesmo cliente em um novo (os originais são excluídos)"}
	// SEG-54: a permissão do pedido segue a «acao», a mesma que o service confere; no catálogo fica a forma geral.
	exigePermissaoParaPedir(permEmMassaItens(itens.Produto, "inativar")+"|"+permEmMassaItens(itens.Produto, "excluir"), "acao_em_massa_produtos")
	exigePermissaoParaPedir(permEmMassaItens(itens.Servico, "inativar")+"|"+permEmMassaItens(itens.Servico, "excluir"), "acao_em_massa_servicos")
	exigePermissaoParaPedir(strings.Join(permsEditarPapeis(), "|"), "acao_em_massa_cadastros")
	for n, tipo := range map[string]itens.Tipo{"acao_em_massa_produtos": itens.Produto, "acao_em_massa_servicos": itens.Servico} {
		permissaoPorArgs[n] = func(raw json.RawMessage) string { return permEmMassaItens(tipo, argsEmMassa(raw).Acao) }
	}
	permissaoPorArgs["acao_em_massa_cadastros"] = permEmMassaCadastros
	for _, n := range []string{"acao_em_massa_produtos", "acao_em_massa_servicos", "acao_em_massa_cadastros"} {
		riscoPorArgs[n] = func(raw json.RawMessage) string {
			if argsEmMassa(raw).Acao == "excluir" {
				return aprovacaomcp.RiscoAlto
			}
			return aprovacaomcp.RiscoMedio
		}
	}
	// Tudo o que a ferramenta recusaria de qualquer jeito é recusado antes de abrir o pedido de aprovação.
	validacaoExtra["acao_em_massa_produtos"] = func(raw json.RawMessage) error {
		var in AcaoEmMassaProdutosIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, err := in.validar()
		return err
	}
	validacaoExtra["acao_em_massa_servicos"] = func(raw json.RawMessage) error {
		var in AcaoEmMassaServicosIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, err := in.validar()
		return err
	}
	validacaoExtra["acao_em_massa_cadastros"] = func(raw json.RawMessage) error {
		var in AcaoEmMassaCadastrosIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, _, err := in.validar()
		return err
	}
	validacaoExtra["agrupar_orcamentos"] = func(raw json.RawMessage) error {
		var in AgruparOrcamentosIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, err := in.validar()
		return err
	}
}

// permsEditarPapeis: o «editar» de cada papel de cadastro.
func permsEditarPapeis() []string {
	var out []string
	for _, p := range cadastros.Papeis {
		out = append(out, cadastros.PermAcaoEmMassa(p, "inativar"))
	}
	return out
}

// argsEmMassa lê o que decide o risco e a permissão do pedido; argumento ilegível volta vazio (a validação recusa antes do pedido).
func argsEmMassa(raw json.RawMessage) (a struct {
	Acao  string `json:"acao"`
	Papel string `json:"papel"`
}) {
	_ = json.Unmarshal(raw, &a) //json:ok argumentos da chamada do agente, não coluna do banco: ilegível fica vazio
	return a
}

// permEmMassaItens é a permissão do pedido das ações em massa de itens: a que o service confere. Sem «acao» válida vale a de editar (a
// ferramenta recusa de qualquer jeito).
func permEmMassaItens(tipo itens.Tipo, acao string) string {
	if itens.ValidarAcaoEmMassaItens(acao) != nil {
		acao = "inativar"
	}
	return itens.PermAcaoEmMassa(tipo, acao)
}

// permEmMassaCadastros é a permissão do pedido de acao_em_massa_cadastros: a que o service confere no papel pedido. No «excluir» vale também
// o «editar» do papel: nenhum escopo MCP leva cadastros.<papel>.excluir (MCP-51), então exigir só ele fecharia a fila de aprovação a toda chave
// (mesmo caso do permEditarLado). A alternativa nunca faz executar direto: sem nenhuma das duas, o service também recusa. Sem «papel»
// válido exige o «editar» dos três (a ferramenta recusa de qualquer jeito).
func permEmMassaCadastros(raw json.RawMessage) string {
	a := argsEmMassa(raw)
	papel, err := papelDe(a.Papel)
	if err != nil {
		return strings.Join(permsEditarPapeis(), "&")
	}
	editar := cadastros.PermAcaoEmMassa(papel, "inativar")
	if a.Acao == "excluir" {
		return cadastros.PermAcaoEmMassa(papel, "excluir") + "|" + editar
	}
	return editar
}

// validar confere os argumentos e devolve a entrada já convertida do service (ids e uuids lidos uma vez só).
func (in AcaoEmMassaProdutosIn) validar() (itens.AcaoEmMassaItens, error) {
	if err := itens.ValidarAcaoEmMassaItens(in.Acao); err != nil {
		return itens.AcaoEmMassaItens{}, err
	}
	ids, err := idsDeEmMassa(in.IDs, 1)
	if err != nil {
		return itens.AcaoEmMassaItens{}, err
	}
	grupo, err := uidPonteiro(in.GrupoID, "grupo_id")
	if err != nil {
		return itens.AcaoEmMassaItens{}, err
	}
	unidade, err := uidPonteiro(in.UnidadeID, "unidade_id")
	if err != nil {
		return itens.AcaoEmMassaItens{}, err
	}
	return itens.AcaoEmMassaItens{IDs: ids, Acao: in.Acao, GrupoID: grupo, UnidadeID: unidade, NCM: in.NCM, CEST: in.CEST,
		Origem: in.Origem, MovimentaEstoque: in.MovimentaEstoque, EmiteNota: in.EmiteNota, VendidoSeparado: in.VendidoSeparado}, nil
}

// validar: papel, ação (com a regra de transportadora, no service de cadastros), ids e vendedor.
func (in AcaoEmMassaCadastrosIn) validar() (cadastros.Papel, cadastros.AcaoEmMassa, error) {
	papel, err := papelDe(in.Papel)
	if err != nil {
		return "", cadastros.AcaoEmMassa{}, err
	}
	if err := cadastros.ValidarAcaoEmMassa(papel, in.Acao); err != nil {
		return "", cadastros.AcaoEmMassa{}, err
	}
	ids, err := idsDeEmMassa(in.IDs, 1)
	if err != nil {
		return "", cadastros.AcaoEmMassa{}, err
	}
	vendedor, err := uidPonteiro(in.VendedorID, "vendedor_id")
	if err != nil {
		return "", cadastros.AcaoEmMassa{}, err
	}
	return papel, cadastros.AcaoEmMassa{IDs: ids, Acao: in.Acao, VendedorID: vendedor}, nil
}

func (in AgruparOrcamentosIn) validar() ([]uuid.UUID, error) {
	return idsDeEmMassa(in.IDs, 2)
}

// confereIDsEmMassa vale para a ferramenta e para a validação antes do pedido: limite de 200 e mínimo
// (o mínimo conta ids distintos, para o pedido de aprovação não abrir com «[a, a]»).
func confereIDsEmMassa(ids []string, minimo int) error {
	if len(num.Unicos(ids)) < minimo {
		if minimo > 1 {
			return apperr.InvalidMsg(fmt.Sprintf("Informe pelo menos %d ids em «ids».", minimo))
		}
		return apperr.InvalidMsg("Informe ao menos um id em «ids».")
	}
	if len(ids) > maxIDsAcaoEmMassa {
		return apperr.InvalidMsg(fmt.Sprintf("Máximo de %d ids por chamada (recebidos: %d). Divida em lotes menores.", maxIDsAcaoEmMassa, len(ids)))
	}
	return nil
}

func idsDeEmMassa(ids []string, minimo int) ([]uuid.UUID, error) {
	if err := confereIDsEmMassa(ids, minimo); err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, 0, len(ids))
	for _, s := range ids {
		//uid:ok texto próprio: «id inválido: <valor>» com o valor recebido
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, apperr.InvalidMsg("id inválido: " + s)
		}
		out = append(out, id)
	}
	return out, nil
}

// ResultadoEmMassa: quantos foram afetados e quais ids pedidos ficaram de fora (não existem, já excluídos, de outro tipo
// ou, em produtos, id de variação: a variação só muda junto com o produto; MCP-30b).
type ResultadoEmMassa struct {
	Solicitados int      `json:"solicitados"`
	Afetados    int      `json:"afetados"`
	Recusados   []string `json:"recusados" jsonschema:"ids pedidos que não foram afetados (não existem, já excluídos, de outro tipo ou de outra empresa). Em produtos, ids de variação são recusados: use o id do produto"`
}

func resultadoEmMassa(pedidos, feitos []uuid.UUID) ResultadoEmMassa {
	unicos := map[uuid.UUID]bool{}
	for _, id := range pedidos {
		unicos[id] = true
	}
	r := ResultadoEmMassa{Solicitados: len(unicos), Afetados: len(feitos), Recusados: []string{}}
	for _, id := range feitos {
		delete(unicos, id)
	}
	for id := range unicos {
		r.Recusados = append(r.Recusados, id.String())
	}
	slices.Sort(r.Recusados)
	return r
}

type AcaoEmMassaProdutosIn struct {
	IDs              []string `json:"ids" maxItems:"1000" jsonschema:"ids (uuid) dos produtos, de 1 a 200 por chamada; id de variação é recusado (use o do produto)"`
	Acao             string   `json:"acao" jsonschema:"ativar, inativar, trocar_grupo, ajustar ou excluir (excluir é classificado como risco alto na fila de aprovação)"`
	GrupoID          string   `json:"grupo_id,omitempty" jsonschema:"trocar_grupo: id do grupo de produtos; vazio remove o grupo"`
	UnidadeID        string   `json:"unidade_id,omitempty" jsonschema:"ajustar: id da nova unidade de venda"`
	NCM              string   `json:"ncm,omitempty" jsonschema:"ajustar: novo NCM (8 dígitos)"`
	CEST             string   `json:"cest,omitempty" jsonschema:"ajustar: novo CEST (7 dígitos)"`
	Origem           *int     `json:"origem,omitempty" minimum:"0" maximum:"8" jsonschema:"ajustar: nova origem da mercadoria (0 a 8)"`
	MovimentaEstoque *bool    `json:"movimenta_estoque,omitempty" jsonschema:"ajustar: recusado em produto com saldo ou com variações"`
	EmiteNota        *bool    `json:"emite_nota,omitempty" jsonschema:"ajustar: o produto sai na nota fiscal"`
	VendidoSeparado  *bool    `json:"vendido_separado,omitempty" jsonschema:"ajustar: pode ser vendido separado, fora do kit"`
}

type AcaoEmMassaCadastrosIn struct {
	Papel      string   `json:"papel" jsonschema:"cliente, fornecedor ou transportadora"`
	IDs        []string `json:"ids" maxItems:"1000" jsonschema:"ids (uuid) dos cadastros, no máximo 200 por chamada"`
	Acao       string   `json:"acao" jsonschema:"ativar, inativar, trocar_vendedor (não se aplica a transportadora) ou excluir (excluir é classificado como risco alto na fila de aprovação)"`
	VendedorID string   `json:"vendedor_id,omitempty" jsonschema:"trocar_vendedor: id do vendedor; vazio remove o vendedor"`
}

type AgruparOrcamentosIn struct {
	IDs []string `json:"ids" maxItems:"1000" jsonschema:"ids (uuid) dos orçamentos do mesmo cliente, de 2 a 200"`
}

func addAcoesEmMassa(b *builder, d Deps) {
	b.em(acesso.IAItens)
	def(b, &mcp.Tool{Name: "acao_em_massa_produtos", Description: "Ação em massa em até 200 produtos, pelo mesmo caminho da lista de produtos: ativar, inativar, trocar_grupo, ajustar (unidade, NCM, CEST, origem, movimenta_estoque, emite_nota, vendido_separado; só os campos informados são alterados; tudo ou nada) ou excluir. A ação vale para o produto e as variações dele; ids de variação são recusados (não são alteradas): use o id do produto. Devolve solicitados, afetados e a lista de ids recusados. Zerar estoque não está disponível aqui (apenas na tela, com confirmação). Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao); excluir é classificado como risco alto.", Annotations: destrutiva},
		func(ctx context.Context, in AcaoEmMassaProdutosIn) (ResultadoEmMassa, error) {
			entrada, err := in.validar()
			if err != nil {
				return ResultadoEmMassa{}, err
			}
			feitos, err := d.Itens.EmMassaIDs(ctx, itens.Produto, entrada)
			if err != nil {
				return ResultadoEmMassa{}, err
			}
			return resultadoEmMassa(entrada.IDs, feitos), nil
		})
	def(b, &mcp.Tool{Name: "acao_em_massa_cadastros", Description: "Ação em massa em até 200 clientes, fornecedores ou transportadoras (papel), pelo mesmo caminho das listas de cadastros: ativar, inativar, trocar_vendedor ou excluir. Devolve solicitados, afetados e a lista de ids recusados. Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao); excluir é classificado como risco alto.", Annotations: destrutiva},
		func(ctx context.Context, in AcaoEmMassaCadastrosIn) (ResultadoEmMassa, error) {
			papel, entrada, err := in.validar()
			if err != nil {
				return ResultadoEmMassa{}, err
			}
			feitos, err := d.Cadastros.EmMassaIDs(ctx, papel, entrada)
			if err != nil {
				return ResultadoEmMassa{}, err
			}
			return resultadoEmMassa(entrada.IDs, feitos), nil
		}, emModulo(acesso.IACadastros))
	def(b, &mcp.Tool{Name: "agrupar_orcamentos", Description: "Junta de 2 a 200 orçamentos do mesmo cliente num orçamento novo (soma os itens); os originais são excluídos. Devolve o orçamento novo. Requer escopo mcp:write; o pedido sempre aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao), mesmo com a classe liberada.", Annotations: destrutiva},
		func(ctx context.Context, in AgruparOrcamentosIn) (vendas.Pedido, error) {
			// MCP-57: vendas.orcamentos.excluir entrou em mcp:write; sem esta trava o agrupamento (que apaga os originais) rodaria direto com a classe liberada.
			if err := soPelaAprovacao(ctx); err != nil {
				return vendas.Pedido{}, err
			}
			ids, err := in.validar()
			if err != nil {
				return vendas.Pedido{}, err
			}
			return d.Vendas.Agrupar(ctx, vendas.Orcamento, ids)
		}, emModulo(acesso.IAVendas))
	conferirAntesDoPedido(b, "agrupar_orcamentos", func(ctx context.Context, in AgruparOrcamentosIn) error { // MCP-71
		ids, err := in.validar()
		if err != nil {
			return err
		}
		return d.Vendas.ConferirAgrupar(ctx, vendas.Orcamento, ids)
	})
}
