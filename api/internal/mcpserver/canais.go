package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/canais"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

type ListarContasCanaisOut struct {
	Items []canais.ContaCanal `json:"items"`
}

type AtividadeCanaisIn struct {
	ContaID string `json:"conta_id,omitempty" jsonschema:"id (uuid) da conta; vazio: todas"`
	Nivel   string `json:"nivel,omitempty" jsonschema:"info, aviso ou erro"`
	Pagina  int    `json:"pagina,omitempty" jsonschema:"página (começa em 1; 25 por página)"`
}

// addCanais registra as ferramentas de leitura dos canais de venda (CV-01). Conectar e desconectar conta ficam só na tela:
// exigem o navegador do vendedor.
func addCanais(b *builder, d Deps) {
	b.em(acesso.IACanais)
	def(b, &mcp.Tool{Name: "listar_contas_canais", Description: "Lista as contas de canais de venda (Mercado Livre, Shopee, Magalu, Amazon) conectadas: canal, loja, situação (conectada, reconectar), última sincronização, motivo do erro e quantas tarefas esperam ou falharam. Nunca mostra credenciais. Exige canais.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (ListarContasCanaisOut, error) {
			l, err := d.Canais.ListarContas(ctx)
			return ListarContasCanaisOut{Items: l}, err
		})
	def(b, &mcp.Tool{Name: "atividade_canais", Description: "Atividade dos canais de venda: sincronizações, falhas de envio e pedidos de reconexão, da mais nova para a mais antiga (25 por página). Exige canais.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in AtividadeCanaisIn) (canais.PaginaAtividadeCanal, error) {
			f := canais.FiltroAtividade{Nivel: in.Nivel, Page: in.Pagina, PerPage: 25}
			if in.ContaID != "" {
				id, err := uid(in.ContaID, "conta_id")
				if err != nil {
					return canais.PaginaAtividadeCanal{}, err
				}
				f.ContaID = id
			}
			return d.Canais.ListarAtividade(ctx, f)
		})

	addAnunciosCanais(b, d)
	addPedidosCanais(b, d)
	addPublicarCanais(b, d)
	addEtiquetasCanais(b, d)
	addPerguntasCanais(b, d)
	addRepassesCanais(b, d)
}

type ListarAnunciosCanaisIn struct {
	ContaID string `json:"conta_id,omitempty" jsonschema:"id (uuid) da conta; vazio: todas"`
	Filtro  string `json:"filtro,omitempty" jsonschema:"vinculados, sem_vinculo, conflitos, preco_divergente ou pausados"`
	Busca   string `json:"busca,omitempty" jsonschema:"título, SKU ou código do anúncio"`
	Pagina  int    `json:"pagina,omitempty" jsonschema:"página (começa em 1; 25 por página)"`
}

type VincularVariacaoCanalIn struct {
	VariacaoID string `json:"variacao_id" jsonschema:"id (uuid) da variação do anúncio (vem em ver o anúncio, campo variacoes)"`
	ItemID     string `json:"item_id,omitempty" jsonschema:"id (uuid) do produto (ou da variação do produto); vazio desvincula a variação"`
	Enviar     *bool  `json:"enviar,omitempty" jsonschema:"false: não enviar esta variação ao canal"`
}

type VincularAnuncioCanalIn struct {
	AnuncioID  string                    `json:"anuncio_id" jsonschema:"id (uuid) do anúncio"`
	ItemID     string                    `json:"item_id,omitempty" jsonschema:"produto a vincular (anúncio sem variações); vazio e sem variações desvincula o anúncio"`
	Variacoes  []VincularVariacaoCanalIn `json:"variacoes,omitempty" maxItems:"1000" jsonschema:"anúncio com variações: uma entrada por variação a vincular ou desvincular"`
	Automatico bool                      `json:"automatico,omitempty" jsonschema:"true volta ao vínculo automático pelo SKU"`
}

type SincronizarAnuncioCanalIn struct {
	AnuncioID string `json:"anuncio_id,omitempty" jsonschema:"id (uuid) do anúncio a reenviar; vazio com conta_id ressincroniza a conta toda"`
	ContaID   string `json:"conta_id,omitempty" jsonschema:"id (uuid) da conta: com anuncio_id vazio, importa os anúncios do canal e reenvia estoque e preço de todos os vinculados"`
	Estoque   bool   `json:"estoque,omitempty" jsonschema:"reenviar o saldo (com anuncio_id)"`
	Preco     bool   `json:"preco,omitempty" jsonschema:"reenviar o preço pela regra do canal (com anuncio_id); a margem mínima pode recusar"`
}

type SincronizarAnuncioCanalOut struct {
	Enfileirado bool `json:"enfileirado"`
	Anuncios    int  `json:"anuncios,omitempty"`
}

// addAnunciosCanais registra as ferramentas de anúncios dos canais (CV-04): listar, vincular e sincronizar.
func addAnunciosCanais(b *builder, d Deps) {
	b.em(acesso.IACanais)
	def(b, &mcp.Tool{Name: "listar_anuncios_canais", Description: "Lista os anúncios dos canais de venda (Mercado Livre, Shopee, Magalu, Amazon): produto vinculado, saldo no Nitrous, quantidade e preço no canal, preço que a regra calcula e a situação (ok, precisa_vinculo, conflito, preco_divergente, abaixo_margem, sync_pausada). Filtros: conta, visão e busca. 25 por página. Exige canais.anuncios.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarAnunciosCanaisIn) (canais.PaginaAnuncioCanal, error) {
			conta, err := uidOpcional(in.ContaID, "conta_id")
			if err != nil {
				return canais.PaginaAnuncioCanal{}, err
			}
			return d.Canais.ListarAnuncios(ctx, canais.FiltroAnuncios{ContaID: conta, Filtro: in.Filtro, Busca: in.Busca, Page: in.Pagina, PerPage: 25})
		})
	def(b, &mcp.Tool{Name: "vincular_anuncio_canal", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Vincula (ou desvincula) um anúncio de canal de venda a um produto do Nitrous. Anúncio com variações: informe cada variação em «variacoes». O vínculo manual não é refeito pela sincronização; «automatico» restaura o vínculo pelo SKU. Vincular passa a enviar o estoque do produto ao canal. Exige canais.anuncios.editar."},
		func(ctx context.Context, in VincularAnuncioCanalIn) (canais.AnuncioCanal, error) {
			id, err := uid(in.AnuncioID, "anuncio_id")
			if err != nil {
				return canais.AnuncioCanal{}, err
			}
			v := canais.VincularAnuncioIn{Automatico: in.Automatico}
			if v.ItemID, err = uidPonteiro(in.ItemID, "item_id"); err != nil {
				return canais.AnuncioCanal{}, err
			}
			for _, x := range in.Variacoes {
				vid, err := uid(x.VariacaoID, "variacao_id")
				if err != nil {
					return canais.AnuncioCanal{}, err
				}
				var item *uuid.UUID
				if item, err = uidPonteiro(x.ItemID, "item_id da variação"); err != nil {
					return canais.AnuncioCanal{}, err
				}
				v.Variacoes = append(v.Variacoes, canais.VincularVariacaoIn{VariacaoID: vid, ItemID: item, Enviar: x.Enviar})
			}
			return d.Canais.VincularAnuncio(ctx, id, v)
		})
	def(b, &mcp.Tool{Name: "sincronizar_anuncio_canal", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Reenvia o estoque e/ou o preço de um anúncio ao canal (preço pela regra do canal, sujeito à margem mínima) ou, só com conta_id, importa os anúncios da conta e reenvia estoque e preço de todos os vinculados. Anúncio sem vínculo ou com a sincronização pausada não é reenviado. Exige canais.anuncios.editar."},
		func(ctx context.Context, in SincronizarAnuncioCanalIn) (SincronizarAnuncioCanalOut, error) {
			if in.AnuncioID == "" {
				//uid:ok texto próprio: «informe anuncio_id ou conta_id válido»
				conta, err := uuid.Parse(in.ContaID)
				if err != nil {
					return SincronizarAnuncioCanalOut{}, apperr.InvalidMsg("informe anuncio_id ou conta_id válido")
				}
				n, err := d.Canais.ResincronizarConta(ctx, conta)
				return SincronizarAnuncioCanalOut{Enfileirado: err == nil, Anuncios: n}, err
			}
			id, err := uid(in.AnuncioID, "anuncio_id")
			if err != nil {
				return SincronizarAnuncioCanalOut{}, err
			}
			err = d.Canais.ReenviarAnuncio(ctx, id, in.Estoque, in.Preco)
			return SincronizarAnuncioCanalOut{Enfileirado: err == nil}, err
		})
}

type ListarPedidosCanaisIn struct {
	ContaID string `json:"conta_id,omitempty" jsonschema:"id (uuid) da conta; vazio: todas"`
	Filtro  string `json:"filtro,omitempty" jsonschema:"pendentes, sem_nota, nota_autorizada, enviados, com_erro ou cancelados; vazio: todos"`
	Busca   string `json:"busca,omitempty" jsonschema:"número do pedido ou do pacote, ou apelido do comprador"`
	Pagina  int    `json:"pagina,omitempty" jsonschema:"página (começa em 1; 25 por página)"`
}

type ImportarPedidosCanaisIn struct {
	ContaID     string `json:"conta_id" jsonschema:"id (uuid) da conta"`
	ExtPedidoID string `json:"ext_pedido_id,omitempty" jsonschema:"número do pedido no canal; vazio importa os novos e refaz os pedidos com pendência"`
}

type ImportarPedidosCanaisOut struct {
	Enfileirado bool `json:"enfileirado"`
}

type FaturarPedidoCanalIn struct {
	PedidoIDs     []string `json:"pedido_ids" maxItems:"1000" jsonschema:"ids (uuid) dos pedidos do canal, como vêm em listar_pedidos_canais; até 200"`
	EnviarAoCanal *bool    `json:"enviar_ao_canal,omitempty" jsonschema:"false: só emitir a nota; o padrão da conta (verdadeiro) envia a nota autorizada ao canal"`
}

type EnviarNFeCanalIn struct {
	PedidoID string `json:"pedido_id" jsonschema:"id (uuid) do pedido do canal"`
}

// addPedidosCanais registra as ferramentas de pedidos dos canais (CV-05): listar, importar agora, emitir a NF-e e enviá-la ao canal.
func addPedidosCanais(b *builder, d Deps) {
	b.em(acesso.IACanais)
	def(b, &mcp.Tool{Name: "listar_pedidos_canais", Description: "Lista os pedidos importados dos canais de venda (Mercado Livre, Shopee, Magalu, Amazon): venda do Nitrous, status no canal, valores, pendência (item sem vínculo, estoque…) e onde a NF-e está (sem_nota, em_andamento, autorizada, enviada, erro). Filtros: conta, visão e busca. 25 por página. Exige canais.pedidos.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarPedidosCanaisIn) (canais.PaginaPedidoDoCanal, error) {
			conta, err := uidOpcional(in.ContaID, "conta_id")
			if err != nil {
				return canais.PaginaPedidoDoCanal{}, err
			}
			return d.Canais.ListarPedidos(ctx, canais.FiltroPedidosCanal{ContaID: conta, Filtro: in.Filtro, Busca: in.Busca, Page: in.Pagina, PerPage: 25})
		})
	def(b, &mcp.Tool{Name: "importar_pedidos_canais", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Enfileira a importação dos pedidos de uma conta de canal de venda: busca os novos e reprocessa os pendentes (por exemplo, depois de vincular o anúncio ao produto). Com ext_pedido_id, apenas esse pedido. Exige canais.sincronizar."},
		func(ctx context.Context, in ImportarPedidosCanaisIn) (ImportarPedidosCanaisOut, error) {
			conta, err := uid(in.ContaID, "conta_id")
			if err != nil {
				return ImportarPedidosCanaisOut{}, err
			}
			err = d.Canais.ImportarPedidosAgora(ctx, conta, in.ExtPedidoID)
			return ImportarPedidosCanaisOut{Enfileirado: err == nil}, err
		})
	def(b, &mcp.Tool{Name: "faturar_pedido_canal", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Emite a NF-e (modelo 55) de pedidos dos canais de venda pelo lote de notas, com atendimento «operação não presencial, pela Internet» e o intermediador do canal, e enfileira o envio de cada nota autorizada ao canal. A nota tem valor fiscal no ambiente da loja. Devolve o lote para acompanhar em listar_lotes_notas. Exige canais.pedidos.faturar, fiscal.notas.criar, fiscal.notas.emitir e vendas.vendas.ver."},
		func(ctx context.Context, in FaturarPedidoCanalIn) (canais.FaturarPedidosOut, error) {
			var ids []uuid.UUID
			for _, x := range in.PedidoIDs {
				//uid:ok texto próprio: «pedido_ids tem um id inválido»
				id, err := uuid.Parse(x)
				if err != nil {
					return canais.FaturarPedidosOut{}, apperr.InvalidMsg("pedido_ids tem um id inválido")
				}
				ids = append(ids, id)
			}
			return d.Canais.FaturarPedidos(ctx, canais.FaturarPedidosIn{PedidoIDs: ids, EnviarAoCanal: in.EnviarAoCanal})
		})
	def(b, &mcp.Tool{Name: "enviar_nfe_ao_canal", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Envia (ou reenvia, depois de uma falha) ao canal a NF-e autorizada de um pedido do canal. Se a nota ainda não foi autorizada, o envio aguarda. Exige canais.pedidos.faturar. Sempre exige aprovação de uma pessoa, mesmo com a classe em «liberar»."},
		func(ctx context.Context, in EnviarNFeCanalIn) (ImportarPedidosCanaisOut, error) {
			id, err := uid(in.PedidoID, "pedido_id")
			if err != nil {
				return ImportarPedidosCanaisOut{}, err
			}
			err = d.Canais.EnviarNotaAoCanal(ctx, id)
			return ImportarPedidosCanaisOut{Enfileirado: err == nil}, err
		})
}

// ---------- publicar anúncio (CV-08) ----------

type SugerirCategoriaAnuncioIn struct {
	ContaID string `json:"conta_id" jsonschema:"id (uuid) da conta do canal"`
	Titulo  string `json:"titulo" jsonschema:"título do anúncio; o canal sugere as categorias mais prováveis"`
}

type SugerirCategoriaAnuncioOut struct {
	Categorias []canais.CategoriaSugeridaCanal `json:"categorias"`
}

type OpcoesPublicarAnuncioIn struct {
	ContaID     string `json:"conta_id" jsonschema:"id (uuid) da conta do canal"`
	ItemID      string `json:"item_id" jsonschema:"id (uuid) do produto"`
	CategoriaID string `json:"categoria_id,omitempty" jsonschema:"categoria escolhida (de sugerir_categoria_anuncio); vazia: apenas os dados do produto"`
	Preco       string `json:"preco,omitempty" jsonschema:"preço para estimar a tarifa; vazio usa o da regra da conta"`
}

type AtributoAnuncioIn struct {
	ID      string `json:"id" jsonschema:"código do atributo (de opcoes_publicar_anuncio)"`
	ValorID string `json:"valor_id,omitempty" jsonschema:"opção escolhida, para atributos de lista"`
	Valor   string `json:"valor,omitempty" jsonschema:"texto ou número"`
	Unidade string `json:"unidade,omitempty" jsonschema:"unidade, para atributos número com unidade"`
}

type PublicarAnuncioCanalIn struct {
	ContaID     string              `json:"conta_id" jsonschema:"id (uuid) da conta do canal"`
	ItemID      string              `json:"item_id" jsonschema:"id (uuid) do produto"`
	Chave       string              `json:"chave,omitempty" jsonschema:"chave de idempotência: repetir com a mesma chave não cria outro anúncio"`
	CategoriaID string              `json:"categoria_id" jsonschema:"categoria final do canal"`
	Titulo      string              `json:"titulo" jsonschema:"título do anúncio, como aparece no canal"`
	Descricao   string              `json:"descricao,omitempty" jsonschema:"descrição do anúncio, opcional"`
	Condicao    string              `json:"condicao,omitempty" jsonschema:"id (uuid) da condição do canal (ex.: new, used); vazio usa a primeira que a categoria aceita"`
	TipoAnuncio string              `json:"tipo_anuncio" jsonschema:"id (uuid) do tipo de anúncio (de opcoes_publicar_anuncio, ex.: gold_special)"`
	Preco       string              `json:"preco,omitempty" jsonschema:"preço fixo do anúncio; vazio usa a regra de preço da conta (vírgula também é aceita; no máximo 2 casas)"`
	Quantidade  *int                `json:"quantidade,omitempty" minimum:"1" jsonschema:"apenas para produto que não controla estoque"`
	FotoIDs     []string            `json:"foto_ids,omitempty" maxItems:"200" jsonschema:"ids das fotos do produto, na ordem; vazio usa todas"`
	Atributos   []AtributoAnuncioIn `json:"atributos,omitempty" maxItems:"200" jsonschema:"atributos do anúncio (ficha técnica do canal)"`
	Modo        string              `json:"modo_envio,omitempty" jsonschema:"modo de envio (de opcoes_publicar_anuncio)"`
	FreteGratis bool                `json:"frete_gratis,omitempty" jsonschema:"true: anúncio com frete grátis"`
	Retirada    bool                `json:"retirada_local,omitempty" jsonschema:"true: aceita retirada no local"`
}

type PublicacaoCanalIn struct {
	PublicacaoID string `json:"publicacao_id" jsonschema:"id (uuid) da publicação"`
}

func publicarEntrada(in PublicarAnuncioCanalIn) (canais.PublicarAnuncioIn, error) {
	conta, err := uid(in.ContaID, "conta_id")
	if err != nil {
		return canais.PublicarAnuncioIn{}, err
	}
	item, err := uid(in.ItemID, "item_id")
	if err != nil {
		return canais.PublicarAnuncioIn{}, err
	}
	out := canais.PublicarAnuncioIn{ContaID: conta, ItemID: item, Chave: in.Chave, CategoriaID: in.CategoriaID, Titulo: in.Titulo, Descricao: in.Descricao, Condicao: in.Condicao,
		TipoAnuncio: in.TipoAnuncio, Preco: in.Preco, Quantidade: in.Quantidade, Frete: canais.FreteAnuncioIn{Modo: in.Modo, FreteGratis: in.FreteGratis, RetiradaLocal: in.Retirada}}
	for _, f := range in.FotoIDs {
		id, err := uid(f, "foto_ids")
		if err != nil {
			return out, err
		}
		out.FotoIDs = append(out.FotoIDs, id)
	}
	for _, a := range in.Atributos {
		out.Atributos = append(out.Atributos, canais.AtributoValorIn{ID: a.ID, ValorID: a.ValorID, Valor: a.Valor, Unidade: a.Unidade})
	}
	return out, nil
}

// addPublicarCanais registra as ferramentas de publicar anúncio (CV-08). Só publicar_anuncio_canal grava; é uma escrita com aprovação
// (risco alto: cria um anúncio público no canal). As outras só leem.
func addPublicarCanais(b *builder, d Deps) {
	b.em(acesso.IACanais)
	def(b, &mcp.Tool{Name: "sugerir_categoria_anuncio", Description: "Pergunta ao canal de venda (Mercado Livre) as categorias mais prováveis para o título de um anúncio. Exige canais.anuncios.ver ou canais.anuncios.publicar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in SugerirCategoriaAnuncioIn) (SugerirCategoriaAnuncioOut, error) {
			conta, err := uid(in.ContaID, "conta_id")
			if err != nil {
				return SugerirCategoriaAnuncioOut{}, err
			}
			cs, err := d.Canais.SugerirCategorias(ctx, conta, in.Titulo)
			return SugerirCategoriaAnuncioOut{Categorias: cs}, err
		})
	def(b, &mcp.Tool{Name: "opcoes_publicar_anuncio", Description: "Mostra o que precisa para publicar um produto como anúncio: fotos e descrição do produto, preço e quantidade pelas regras da conta e, com a categoria, os atributos (os obrigatórios primeiro), os tipos de anúncio com a tarifa estimada, as condições e os modos de envio. Exige canais.anuncios.ver ou canais.anuncios.publicar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in OpcoesPublicarAnuncioIn) (canais.OpcoesPublicacao, error) {
			conta, err := uid(in.ContaID, "conta_id")
			if err != nil {
				return canais.OpcoesPublicacao{}, err
			}
			item, err := uid(in.ItemID, "item_id")
			if err != nil {
				return canais.OpcoesPublicacao{}, err
			}
			return d.Canais.OpcoesPublicacao(ctx, canais.OpcoesPublicacaoIn{ContaID: conta, ItemID: item, CategoriaID: in.CategoriaID, Preco: in.Preco})
		})
	def(b, &mcp.Tool{Name: "previa_publicar_anuncio", Description: "Confere um anúncio antes de publicar, sem enviar nada: devolve o que sairia (título, categoria, preço, quantidade, tarifa, fotos) e, em «campos», o que corrigir (atributos.<ID> para atributos obrigatórios). Mesmos parâmetros de publicar_anuncio_canal. Exige canais.anuncios.ver ou canais.anuncios.publicar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in PublicarAnuncioCanalIn) (canais.PreviaPublicacao, error) {
			e, err := publicarEntrada(in)
			if err != nil {
				return canais.PreviaPublicacao{}, err
			}
			return d.Canais.PrevisaoPublicacao(ctx, e)
		})
	def(b, &mcp.Tool{Name: "publicar_anuncio_canal", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Publica um produto do Nitrous como anúncio NOVO no canal de venda (cria um anúncio público). Valida antes (confira com previa_publicar_anuncio); a publicação fica pendente e o Nitrous envia as fotos do produto, cria o anúncio e o vincula ao produto, com estoque e preço pelas regras da conta. Repetir com a mesma «chave» não cria outro anúncio. Acompanhe com situacao_publicacao_canal. Exige canais.anuncios.publicar. Sempre exige aprovação de uma pessoa, mesmo com a classe em «liberar»."},
		func(ctx context.Context, in PublicarAnuncioCanalIn) (canais.Publicacao, error) {
			e, err := publicarEntrada(in)
			if err != nil {
				return canais.Publicacao{}, err
			}
			return d.Canais.PublicarAnuncio(ctx, e)
		})
	def(b, &mcp.Tool{Name: "situacao_publicacao_canal", Description: "Mostra a situação de uma publicação de anúncio (pendente, enviando, publicada com o código e o endereço do anúncio, ou falhou com o motivo e os campos a corrigir). Exige canais.anuncios.ver ou canais.anuncios.publicar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in PublicacaoCanalIn) (canais.Publicacao, error) {
			id, err := uid(in.PublicacaoID, "publicacao_id")
			if err != nil {
				return canais.Publicacao{}, err
			}
			return d.Canais.ObterPublicacao(ctx, id)
		})
}

type ListarRepassesCanaisIn struct {
	ContaID string `json:"conta_id,omitempty" jsonschema:"id (uuid) da conta; vazio: todas"`
	Estado  string `json:"estado,omitempty" jsonschema:"previsto, recebido, divergente, conciliado ou a_conciliar (liberado e ainda sem conciliação); vazio: todos"`
	Busca   string `json:"busca,omitempty" jsonschema:"número do pedido ou do pacote, ou apelido do comprador"`
	De      string `json:"de,omitempty" jsonschema:"pedidos criados a partir desta data (AAAA-MM-DD)"`
	Ate     string `json:"ate,omitempty" jsonschema:"pedidos criados até esta data (AAAA-MM-DD)"`
	Pagina  int    `json:"pagina,omitempty" jsonschema:"página (começa em 1; 25 por página)"`
}

type ResumoRepassesCanaisIn struct {
	ContaID string `json:"conta_id,omitempty" jsonschema:"id (uuid) da conta; vazio soma todas"`
	De      string `json:"de,omitempty" jsonschema:"pedidos criados a partir desta data (AAAA-MM-DD)"`
	Ate     string `json:"ate,omitempty" jsonschema:"pedidos criados até esta data (AAAA-MM-DD)"`
}

type AtualizarRepassesCanaisIn struct {
	ContaID string `json:"conta_id" jsonschema:"id (uuid) da conta"`
}

type AtualizarRepassesCanaisOut struct {
	Consultados int `json:"consultados"`
}

// addRepassesCanais registra as ferramentas de tarifas e repasses dos canais (CV-11). A planilha do Mercado Pago e a conciliação com o
// extrato ficam na tela (arquivo e escolha da linha do banco); o agente lê os repasses e pede a nova consulta da Shopee.
func addRepassesCanais(b *builder, d Deps) {
	b.em(acesso.IACanais)
	def(b, &mcp.Tool{Name: "listar_repasses_canais", Description: "Lista os repasses dos pedidos dos canais de venda (um por pedido): comissão, tarifa fixa e frete do vendedor, o líquido previsto, o valor liberado pelo canal, a diferença e o estado (previsto, recebido, divergente, conciliado). No Mercado Livre o valor liberado vem do relatório de liberações do Mercado Pago importado na tela; na Shopee, do detalhe de pagamento. Filtros: conta, estado, busca e período. 25 por página. Exige canais.repasses.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarRepassesCanaisIn) (canais.PaginaRepasses, error) {
			conta, err := uidOpcional(in.ContaID, "conta_id")
			if err != nil {
				return canais.PaginaRepasses{}, err
			}
			return d.Canais.ListarRepasses(ctx, canais.FiltroRepasses{ContaID: conta, Estado: in.Estado, Busca: in.Busca, De: in.De, Ate: in.Ate, Page: in.Pagina, PerPage: 25})
		})
	def(b, &mcp.Tool{Name: "resumo_repasses_canais", Description: "Soma as tarifas dos canais de venda no período (comissão, tarifa fixa, frete do vendedor), o valor a liberar pelo canal, o valor já recebido, as diferenças e o valor a conciliar. Exige canais.repasses.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ResumoRepassesCanaisIn) (canais.ResumoRepasses, error) {
			conta, err := uidOpcional(in.ContaID, "conta_id")
			if err != nil {
				return canais.ResumoRepasses{}, err
			}
			return d.Canais.ResumoRepasses(ctx, canais.FiltroRepasses{ContaID: conta, De: in.De, Ate: in.Ate})
		})
	def(b, &mcp.Tool{Name: "atualizar_repasses_canais", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Refaz a consulta das tarifas reais e das liberações dos pedidos ainda sem repasse numa conta de canal que informa o detalhe de pagamento (Shopee), 40 pedidos por vez. No Mercado Livre não se aplica: o relatório de liberações do Mercado Pago é importado na tela. Exige canais.repasses.conciliar."},
		func(ctx context.Context, in AtualizarRepassesCanaisIn) (AtualizarRepassesCanaisOut, error) {
			conta, err := uid(in.ContaID, "conta_id")
			if err != nil {
				return AtualizarRepassesCanaisOut{}, err
			}
			n, err := d.Canais.AtualizarRepasses(ctx, conta)
			return AtualizarRepassesCanaisOut{Consultados: n}, err
		})
}
