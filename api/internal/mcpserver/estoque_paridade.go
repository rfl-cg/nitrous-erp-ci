package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/idempotencia"
)

// MCP-53: Estoque passa à paridade por operação. As ferramentas daqui chamam o mesmo estoque.Service das rotas HTTP (permissões,
// fechamento do período e conferência de versão são as dele). Ficam fora do agente, com o motivo em mcpparidade/dominios_test.go:
// zerar o estoque da loja, aprovar a diferença de contagem e a exportação do rastreio do lote em arquivo.

type ListarAjustesIn struct {
	LojaID string `json:"loja_id,omitempty" jsonschema:"padrão: a loja da chave"`
	Tipo   string `json:"tipo,omitempty" jsonschema:"entrada, saida ou zerar (vazio: todos)"`
	De     string `json:"de,omitempty" jsonschema:"AAAA-MM-DD"`
	Ate    string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type PerdaEstoqueIn struct {
	MotivoID       string                 `json:"motivo_id" jsonschema:"id (uuid) do motivo de perda (listar_motivos_perda_estoque)"`
	Observacoes    string                 `json:"observacoes,omitempty" jsonschema:"observação livre da perda (até 2000 caracteres)"`
	Itens          []estoque.ItemQtdInput `json:"itens" maxItems:"500" jsonschema:"produtos e quantidades que saem do estoque da loja da chave"`
	IdempotencyKey string                 `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

type SalvarMotivoPerdaEstoqueIn struct {
	edicao.Precondicao
	ID   string `json:"id,omitempty" jsonschema:"id (uuid) do motivo a editar; vazio: criar um novo"`
	Nome string `json:"nome" jsonschema:"motivo de perda de estoque (até 60 caracteres)"`
}

type CiclicaAceiteIn struct {
	LojaID  string      `json:"loja_id,omitempty" jsonschema:"padrão: a loja da chave"`
	ItemIDs []uuid.UUID `json:"item_ids,omitempty" maxItems:"200" jsonschema:"aceitar só parte da rodada sugerida (ids dos produtos); vazio: a rodada completa"`
}

type CiclicaConfigIn struct {
	LojaID          string `json:"loja_id,omitempty" jsonschema:"padrão: a loja da chave"`
	Ligado          bool   `json:"ligado" jsonschema:"ativa ou desativa a contagem cíclica da loja (desativada por padrão)"`
	FreqADias       int    `json:"freq_a_dias" minimum:"1" maximum:"730" jsonschema:"classe A da Curva ABC: contar novamente depois de tantos dias (1 a 730)"`
	FreqBDias       int    `json:"freq_b_dias" minimum:"1" maximum:"730" jsonschema:"classe B: contar novamente depois de tantos dias (1 a 730)"`
	FreqCDias       int    `json:"freq_c_dias" minimum:"1" maximum:"730" jsonschema:"classe C e produto sem venda: contar novamente depois de tantos dias (1 a 730)"`
	DivergenciaDias int    `json:"divergencia_dias" minimum:"1" maximum:"730" jsonschema:"produto com diferença na última contagem ou saldo negativo volta depois de tantos dias (1 a 730)"`
	TamanhoRodada   int    `json:"tamanho_rodada" minimum:"1" maximum:"200" jsonschema:"máximo de produtos por rodada (1 a 200)"`
	DiaSemana       int    `json:"dia_semana,omitempty" minimum:"1" maximum:"7" jsonschema:"dia do envio do aviso da rodada, 1 = segunda … 7 = domingo; vazio mantém o dia atual (padrão 1)"`
}

type EsperaIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da anotação da lista de espera (listar_lista_espera)"`
}

type AtualizarLoteIn struct {
	edicao.Precondicao
	ID         string `json:"id" jsonschema:"id (uuid) do lote (listar_lotes)"`
	Fabricacao string `json:"fabricacao,omitempty" jsonschema:"data de fabricação AAAA-MM-DD; vazio remove"`
	Validade   string `json:"validade,omitempty" jsonschema:"data de validade AAAA-MM-DD; vazio remove (o produto pode exigir validade)"`
}

type ListarDesempenhoFornecedoresIn struct {
	Meses         int         `json:"meses,omitempty" jsonschema:"janela: 6 ou 12 meses (padrão 12)"`
	FornecedorIDs []uuid.UUID `json:"fornecedor_ids,omitempty" maxItems:"1000" jsonschema:"apenas estes fornecedores (ids); vazio: todos com compra no período"`
}

type ListarTransferenciasIn struct {
	Codigo        string `json:"codigo,omitempty" jsonschema:"número da transferência"`
	LojaOrigemID  string `json:"loja_origem_id,omitempty" jsonschema:"apenas as que saíram desta loja"`
	LojaDestinoID string `json:"loja_destino_id,omitempty" jsonschema:"apenas as destinadas a esta loja"`
	Situacao      string `json:"situacao,omitempty" jsonschema:"concluida, em_transito, recebida, recebida_com_divergencia ou cancelada (vazio: todas)"`
	De            string `json:"de,omitempty" jsonschema:"AAAA-MM-DD"`
	Ate           string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD"`
	Pagina        int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type TransferenciaIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da transferência (listar_transferencias)"`
}

func addEstoqueParidade(b *builder, d Deps) {
	b.em(acesso.IAEstoque)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}

	// Ajustes e perdas
	def(b, &mcp.Tool{Name: "listar_ajustes_estoque", Description: "Lista os ajustes de estoque da loja (entradas, saídas, perdas e zerar), com número, tipo, motivo, usuário e total, do mais recente ao mais antigo. Os custos só são retornados com a permissão de custos. Requer estoque.ajustes.ver. 25 por página.", Annotations: ro},
		func(ctx context.Context, in ListarAjustesIn) (estoque.Pagina[estoque.Ajuste], error) {
			return d.Estoque.ListarAjustes(ctx, estoque.FiltroAjustes{Periodo: estoque.Periodo{De: in.De, Ate: in.Ate}, LojaID: in.LojaID, Tipo: in.Tipo, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "ver_ajuste_estoque", Description: "Mostra um ajuste de estoque com os produtos, as quantidades e, com a permissão de custos, o custo de cada linha. O id vem de listar_ajustes_estoque. Requer estoque.ajustes.ver.", Annotations: ro},
		func(ctx context.Context, in IDIn) (estoque.Ajuste, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.Ajuste{}, err
			}
			return d.Estoque.ObterAjuste(ctx, id)
		})
	def(b, &mcp.Tool{Name: "registrar_perda_estoque", Description: "Registra a perda ou o descarte de produtos (quebra, vencimento, furto, amostra, uso interno): dá saída no estoque da loja da chave com o motivo escolhido em listar_motivos_perda_estoque. Com idempotency_key, repetir a chamada devolve o mesmo ajuste. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in PerdaEstoqueIn) (estoque.Ajuste, error) {
			motivo, err := uid(in.MotivoID, "motivo_id")
			if err != nil {
				return estoque.Ajuste{}, err
			}
			x := estoque.PerdaInput{MotivoID: motivo, Observacoes: in.Observacoes, Itens: in.Itens}
			ctx, err = idempotencia.ComChave(ctx, "mcp:registrar-perda-estoque", in.IdempotencyKey, x)
			if err != nil {
				return estoque.Ajuste{}, err
			}
			return d.Estoque.CriarPerda(ctx, x)
		})
	conferirAntesDoPedido(b, "registrar_perda_estoque", func(ctx context.Context, in PerdaEstoqueIn) error {
		return estoque.RecusarCustoAjuste(acesso.MoldarParaIA(ctx), in.Itens)
	})
	def(b, &mcp.Tool{Name: "listar_motivos_perda_estoque", Description: "Lista os motivos de perda de estoque da empresa (quebra, vencimento, furto, amostra, uso interno e os que a empresa criou), com quantas perdas usam cada um e atualizado_em. Requer estoque.auxiliares.ver ou estoque.ajustes.ver.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[estoque.MotivoPerdaEstoque], error) {
			l, err := d.Estoque.ListarMotivosPerda(ctx)
			return ItensOut[estoque.MotivoPerdaEstoque]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_motivo_perda_estoque", Description: "Cria (sem id) ou edita um motivo de perda de estoque. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarMotivoPerdaEstoqueIn) (estoque.MotivoPerdaEstoque, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return estoque.MotivoPerdaEstoque{}, err
			}
			return d.Estoque.SalvarMotivoPerda(ctx, id, estoque.MotivoPerdaEstoqueInput{Precondicao: in.Precondicao, Nome: in.Nome})
		})
	def(b, &mcp.Tool{Name: "excluir_motivo_perda_estoque", Description: "Exclui um motivo de perda de estoque (recusa se já há perdas com ele). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			return excluirAux(in.ID, func(id uuid.UUID) error { return d.Estoque.ExcluirMotivoPerda(ctx, id) })
		})

	// Contagem cíclica
	def(b, &mcp.Tool{Name: "aceitar_contagem_ciclica", Description: "Aceita a rodada sugerida por sugestao_contagem_ciclica e abre a contagem com esses produtos (a rodada completa ou apenas os item_ids informados). Nada muda no estoque até fechar_contagem. Requer escopo mcp:write (estoque.contagens.gerir e estoque.contagens.ver).", Annotations: escrita},
		func(ctx context.Context, in CiclicaAceiteIn) (estoque.ContagemDetalhe, error) {
			return d.Estoque.AceitarCiclica(ctx, estoque.CiclicaAceiteInput{LojaID: in.LojaID, ItemIDs: in.ItemIDs})
		})
	def(b, &mcp.Tool{Name: "ver_config_contagem_ciclica", Description: "Configuração da contagem cíclica da loja: se está ativada, a frequência de cada classe da Curva ABC (A, B e C), a de quem divergiu, o tamanho da rodada e o dia da semana do aviso. Desativada por padrão. Requer estoque.contagens.ver.", Annotations: ro},
		func(ctx context.Context, in ContagensAbertasIn) (estoque.CiclicaConfig, error) {
			return d.Estoque.ObterCiclicaConfig(ctx, in.LojaID)
		})
	def(b, &mcp.Tool{Name: "salvar_config_contagem_ciclica", Description: "Ativa e ajusta a contagem cíclica da loja (substitui tudo: parta do retorno de ver_config_contagem_ciclica): frequências A, B e C em dias, prazo em dias para recontar o produto que divergiu, tamanho da rodada e dia da semana. Requer escopo mcp:write (estoque.contagens.gerir).", Annotations: escrita},
		func(ctx context.Context, in CiclicaConfigIn) (estoque.CiclicaConfig, error) {
			return d.Estoque.SalvarCiclicaConfig(ctx, estoque.CiclicaConfigInput{LojaID: in.LojaID, Ligado: in.Ligado, FreqADias: in.FreqADias, FreqBDias: in.FreqBDias,
				FreqCDias: in.FreqCDias, DivergenciaDias: in.DivergenciaDias, TamanhoRodada: in.TamanhoRodada, DiaSemana: in.DiaSemana})
		})

	// Lista de espera
	def(b, &mcp.Tool{Name: "marcar_avisado_lista_espera", Description: "Registra, numa anotação da lista de espera, que uma pessoa avisou o cliente sobre o produto já recebido (o sistema não envia nada ao cliente). Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in EsperaIDIn) (estoque.EsperaItem, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.EsperaItem{}, err
			}
			return d.Estoque.MudarEspera(ctx, id, "avisei")
		})
	def(b, &mcp.Tool{Name: "cancelar_lista_espera", Description: "Cancela a anotação de um cliente na lista de espera de um produto. Não há como reabrir: para voltar, anote novamente com anotar_lista_espera. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in EsperaIDIn) (estoque.EsperaItem, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.EsperaItem{}, err
			}
			return d.Estoque.MudarEspera(ctx, id, "cancelar")
		})

	// Lotes
	def(b, &mcp.Tool{Name: "atualizar_lote", Description: "Corrige a data de fabricação e a validade de um lote (vazio remove a data; o produto pode exigir validade). Afeta a ordem de saída dos lotes (FEFO) e no bloqueio de lote vencido. Na edição, envie versao (atualizado_em) para recusar alteração sobre um lote já modificado. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in AtualizarLoteIn) (estoque.LoteDatas, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return estoque.LoteDatas{}, err
			}
			return d.Estoque.AtualizarLote(ctx, id, estoque.LoteDatasInput{Precondicao: in.Precondicao, Fabricacao: in.Fabricacao, Validade: in.Validade})
		})

	// Desempenho de fornecedores
	def(b, &mcp.Tool{Name: "listar_desempenho_fornecedores", Description: "Nota de 0 a 10 de cada fornecedor com compra nos últimos 6 ou 12 meses (prazo, entrega, preço e devolução; o preço só é retornado com relatorios.custos.ver). Para a ficha de um fornecedor use consultar_desempenho_fornecedor. Apenas as lojas a que há acesso.", Annotations: ro},
		func(ctx context.Context, in ListarDesempenhoFornecedoresIn) (estoque.DesempenhoLista, error) {
			return d.Estoque.ListarDesempenhoFornecedores(ctx, estoque.FiltroDesempenhoLista{FiltroDesempenho: estoque.FiltroDesempenho{Meses: in.Meses}, FornecedorIDs: in.FornecedorIDs})
		})

	// Transferências
	def(b, &mcp.Tool{Name: "listar_transferencias", Description: "Lista as transferências de estoque entre lojas, com número, origem, destino, situação (concluída, em trânsito, recebida, recebida com divergência ou cancelada) e itens, da mais nova à mais antiga. Requer estoque.transferencias.ver. 25 por página.", Annotations: ro},
		func(ctx context.Context, in ListarTransferenciasIn) (estoque.Pagina[estoque.Transferencia], error) {
			return d.Estoque.ListarTransferencias(ctx, estoque.FiltroTransferencias{Periodo: estoque.Periodo{De: in.De, Ate: in.Ate}, Codigo: in.Codigo,
				LojaOrigemID: in.LojaOrigemID, LojaDestinoID: in.LojaDestinoID, Situacao: in.Situacao, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "ver_transferencia", Description: "Mostra uma transferência de estoque com os produtos, as quantidades enviadas e recebidas e a situação. O id vem de listar_transferencias. Requer estoque.transferencias.ver.", Annotations: ro},
		func(ctx context.Context, in TransferenciaIDIn) (estoque.Transferencia, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.Transferencia{}, err
			}
			return d.Estoque.ObterTransferencia(ctx, id)
		})
	def(b, &mcp.Tool{Name: "cancelar_transferencia", Description: "Cancela uma transferência «em trânsito» (empresa com transferência em dois passos): a mercadoria volta ao saldo da loja de origem. Não se aplica à já recebida, nem se a NF-e dela já foi autorizada (cancele a nota antes). Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in TransferenciaIDIn) (estoque.Transferencia, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return estoque.Transferencia{}, err
			}
			return d.Estoque.CancelarTransferencia(ctx, id)
		})
}
