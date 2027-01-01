package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/canais"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// MCP-58: Canais de venda passa à paridade por operação. As ferramentas daqui chamam o mesmo canais.Service das rotas HTTP (permissões, loja e conferência de
// conta são as dele; nenhuma chamada a canal é feita pela ferramenta). Reaproveitam addCanais (listar, vincular, publicar, etiquetas, perguntas e repasses já
// existiam). O que reenvia estoque e preço (reenviar-anuncio-canal) e ressincroniza a conta (ressincronizar-conta-canal) continua em sincronizar_anuncio_canal.
//
// Só passa pela fila de aprovação: a conciliação do repasse (dá baixa em conta a receber) e o lote de anúncios que PAUSA (lote_anuncios_canais com acao=pausar),
// mesmo com a classe em «liberar» (a ferramenta recusa fora do canal da aprovação: soPelaAprovacao).
// Ficam fora do agente, com o motivo em mcpparidade/dominios_test.go: o OAuth do canal (iniciar, retorno), o aviso de entrada (webhook), desconectar a conta, o
// arquivo de etiquetas e o PDF da separação (binário), as três configurações da conta (taxas, pedidos e tarifas), as solicitações de dados da LGPD e a entrega delas
// (todas pedem canais.configurar, que nenhum escopo mcp:read ou mcp:write leva; veja PENDENCIAS.md).

type AnuncioCanalIDIn struct {
	AnuncioID string `json:"anuncio_id" jsonschema:"id (uuid) do anúncio, conforme retornado em listar_anuncios_canais"`
}

type ContaCanalIDIn struct {
	ContaID string `json:"conta_id" jsonschema:"id (uuid) da conta do canal, conforme retornado em listar_contas_canais"`
}

type VerConfigContaCanalIn struct {
	ContaID string `json:"conta_id" jsonschema:"id (uuid) da conta do canal, conforme retornado em listar_contas_canais"`
	Tipo    string `json:"tipo" enum:"conta,pedidos,tarifas" jsonschema:"qual configuração ler: conta (regras de preço e estoque), pedidos (mapa de status e opções fiscais) ou tarifas (conta do plano das tarifas e conta bancária dos repasses)"`
}

type ConfigContaCanalOut struct {
	Tipo    string                     `json:"tipo" jsonschema:"o tipo pedido: conta, pedidos ou tarifas"`
	Conta   *canais.ConfigContaCanal   `json:"conta,omitempty" jsonschema:"regras de preço e estoque da conta (apenas com tipo conta)"`
	Pedidos *canais.ConfigPedidosCanal `json:"pedidos,omitempty" jsonschema:"mapa de status e opções fiscais da conta (apenas com tipo pedidos)"`
	Tarifas *canais.ConfigTarifas      `json:"tarifas,omitempty" jsonschema:"conta do plano das tarifas e conta bancária dos repasses (apenas com tipo tarifas)"`
}

type SincronizarContaCanalOut struct {
	Enfileirado bool `json:"enfileirado" jsonschema:"true: a sincronização da conta entrou na fila"`
}

type PedidoCanalIDIn struct {
	PedidoID string `json:"pedido_id" jsonschema:"id (uuid) do pedido do canal, conforme retornado em listar_pedidos_canais"`
}

type ListarPublicacoesCanaisIn struct {
	ContaID string `json:"conta_id,omitempty" jsonschema:"apenas as publicações desta conta (uuid)"`
	ItemID  string `json:"item_id,omitempty" jsonschema:"apenas as publicações deste produto (uuid)"`
	Estado  string `json:"estado,omitempty" enum:"pendente,enviando,publicada,falhou" jsonschema:"apenas neste estado: pendente, enviando, publicada ou falhou; vazio: todos"`
}

type RepasseCanalIDIn struct {
	RepasseID string `json:"repasse_id" jsonschema:"id (uuid) do repasse, conforme retornado em listar_repasses_canais"`
}

type ConciliarRepasseCanalIn struct {
	RepasseID           string `json:"repasse_id" jsonschema:"id (uuid) do repasse a conciliar, conforme retornado em listar_repasses_canais"`
	ExtratoLinhaID      string `json:"extrato_linha_id,omitempty" jsonschema:"id (uuid) da linha de crédito do extrato; vazio usa a que o relatório trouxe (Mercado Pago) ou a única pendente com o mesmo valor, perto da data (Shopee)"`
	ConfirmarDiferenca  bool   `json:"confirmar_diferenca,omitempty" jsonschema:"true confirma a conciliação quando a diferença lançada como tarifa não é a esperada do canal; sem isso a ferramenta recusa e informa o valor"`
	ConfirmarMaquininha bool   `json:"confirmar_cobranca_na_maquininha,omitempty" jsonschema:"true para seguir mesmo havendo cobrança na maquininha; só depois de a pessoa confirmar"`
}

type ImportarLiberacoesCanaisIn struct {
	ContaBancariaID string `json:"conta_bancaria_id" jsonschema:"id (uuid) da conta bancária que recebe os repasses (a do Mercado Pago)"`
	NomeArquivo     string `json:"nome_arquivo,omitempty" jsonschema:"nome do arquivo do relatório, apenas para o histórico"`
	Conteudo        string `json:"conteudo" minLength:"1" maxLength:"5242880" jsonschema:"texto do relatório de liberações do Mercado Pago (CSV, até 5 MB); reenviar o mesmo relatório não duplica nada"`
}

type SalvarRespostaRapidaCanalIn struct {
	ID     string `json:"id,omitempty" jsonschema:"id (uuid) da resposta rápida a editar; vazio cadastra uma nova"`
	Titulo string `json:"titulo" minLength:"1" maxLength:"60" jsonschema:"nome curto da resposta, até 60 caracteres"`
	Texto  string `json:"texto" minLength:"1" maxLength:"2000" jsonschema:"texto da resposta, até 2000 caracteres; sem telefone, e-mail nem endereço de site (os canais bloqueiam)"`
}

type RespostaRapidaCanalIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da resposta rápida, conforme retornado em listar_respostas_rapidas_canais"`
}

type PausarAnuncioCanalIn struct {
	AnuncioID string `json:"anuncio_id" jsonschema:"id (uuid) do anúncio, conforme retornado em listar_anuncios_canais"`
	Pausada   bool   `json:"pausada" jsonschema:"true pausa o envio de estoque e de preço do anúncio ao canal; false retoma"`
}

type SalvarRegrasAnuncioCanalIn struct {
	AnuncioID    string  `json:"anuncio_id" jsonschema:"id (uuid) do anúncio, conforme retornado em listar_anuncios_canais"`
	EnviaEstoque bool    `json:"envia_estoque" jsonschema:"true envia o saldo do produto ao canal"`
	EnviaPreco   bool    `json:"envia_preco,omitempty" jsonschema:"true envia o preço pela regra do canal (a margem mínima da conta pode recusar)"`
	PrecoFixo    *string `json:"preco_fixo,omitempty" jsonschema:"preço fixo do anúncio no canal (ponto decimal, até 2 casas); vazio usa a regra do canal"`
	QtdFixa      *int    `json:"qtd_fixa,omitempty" minimum:"0" maximum:"1000000" jsonschema:"quantidade fixa (vale na regra de estoque «reservado»); vazio segue o saldo"`
}

type LoteAnunciosCanaisIn struct {
	AnuncioIDs []string `json:"anuncio_ids" minItems:"1" maxItems:"200" jsonschema:"ids (uuid) dos anúncios, como vêm em listar_anuncios_canais; de 1 a 200"`
	Acao       string   `json:"acao" enum:"estoque,preco,pausar,retomar" jsonschema:"ação aplicada a todos: estoque e preco reenviam ao canal; pausar suspende o envio (exige a aprovação de uma pessoa); retomar volta a enviar"`
}

func (in LoteAnunciosCanaisIn) validar() ([]string, error) {
	switch in.Acao {
	case "estoque", "preco", "pausar", "retomar":
	default:
		return nil, apperr.InvalidMsg("acao deve ser estoque, preco, pausar ou retomar")
	}
	if len(in.AnuncioIDs) == 0 || len(in.AnuncioIDs) > 200 {
		return nil, apperr.InvalidMsg("anuncio_ids deve ter de 1 a 200 ids")
	}
	return in.AnuncioIDs, nil
}

func init() {
	// MCP-58: o lote que pausa só passa pela fila (como a exclusão em massa de itens, MCP-56): risco alto e aprovação obrigatória; estoque, preço e retomar
	// seguem a regra da classe (risco médio).
	riscoPorArgs["lote_anuncios_canais"] = func(raw json.RawMessage) string {
		var a struct {
			Acao string `json:"acao"`
		}
		if json.Unmarshal(raw, &a) == nil && a.Acao == "pausar" {
			return aprovacaomcp.RiscoAlto
		}
		return aprovacaomcp.RiscoMedio
	}
	excluirSoPelaFila["lote_anuncios_canais"] = true
	validacaoExtra["lote_anuncios_canais"] = func(raw json.RawMessage) error {
		var in LoteAnunciosCanaisIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, err := in.validar()
		return err
	}
}

func addCanaisParidade(b *builder, d Deps) {
	b.em(acesso.IACanais)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}

	// Leituras
	def(b, &mcp.Tool{Name: "ver_anuncio_canal", Description: "Mostra um anúncio de canal de venda com as variações: produto vinculado, saldo no Nitrous, quantidade e preço no canal, preço que a regra calcula, regras do anúncio e situação. Exige canais.anuncios.ver.", Annotations: ro},
		func(ctx context.Context, in AnuncioCanalIDIn) (canais.AnuncioCanal, error) {
			id, err := uid(in.AnuncioID, "anuncio_id")
			if err != nil {
				return canais.AnuncioCanal{}, err
			}
			return d.Canais.ObterAnuncio(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_canais_disponiveis", Description: "Lista os canais de venda que têm conector ativo neste servidor (aplicativo configurado) e podem ser conectados pela tela. Exige canais.ver.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[canais.CanalDisponivel], error) {
			l, err := d.Canais.CanaisDisponiveis(ctx)
			return ItensOut[canais.CanalDisponivel]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "ver_conta_canal", Description: "Mostra uma conta de canal de venda conectada: canal, loja, situação (conectada, reconectar), última sincronização, motivo do erro e quantas tarefas esperam ou falharam. Nunca mostra credenciais. Exige canais.ver.", Annotations: ro},
		func(ctx context.Context, in ContaCanalIDIn) (canais.ContaCanal, error) {
			id, err := uid(in.ContaID, "conta_id")
			if err != nil {
				return canais.ContaCanal{}, err
			}
			return d.Canais.ObterConta(ctx, id)
		})
	def(b, &mcp.Tool{Name: "ver_config_conta_canal", Description: "Mostra uma configuração da conta de canal de venda: tipo conta (ajuste do canal, arredondamento, margem mínima, tabela de origem e regra de estoque), pedidos (mapa de status e opções fiscais) ou tarifas (conta do plano das tarifas e conta bancária dos repasses). Somente leitura, sem credenciais; para alterar, use a tela. Exige canais.ver.", Annotations: ro},
		func(ctx context.Context, in VerConfigContaCanalIn) (ConfigContaCanalOut, error) {
			id, err := uid(in.ContaID, "conta_id")
			if err != nil {
				return ConfigContaCanalOut{}, err
			}
			out := ConfigContaCanalOut{Tipo: in.Tipo}
			switch in.Tipo {
			case "conta":
				c, err := d.Canais.ObterConfigConta(ctx, id)
				out.Conta = &c
				return out, err
			case "pedidos":
				c, err := d.Canais.ObterConfigPedidos(ctx, id)
				out.Pedidos = &c
				return out, err
			case "tarifas":
				c, err := d.Canais.ObterConfigTarifas(ctx, id)
				out.Tarifas = &c
				return out, err
			}
			return ConfigContaCanalOut{}, apperr.InvalidMsg("tipo deve ser conta, pedidos ou tarifas")
		})
	def(b, &mcp.Tool{Name: "ver_pedido_canal", Description: "Mostra um pedido importado de canal de venda com a linha do tempo: venda do Nitrous, status no canal, valores, pendência, onde a NF-e está e o histórico. Exige canais.pedidos.ver.", Annotations: ro},
		func(ctx context.Context, in PedidoCanalIDIn) (canais.PedidoDoCanal, error) {
			id, err := uid(in.PedidoID, "pedido_id")
			if err != nil {
				return canais.PedidoDoCanal{}, err
			}
			return d.Canais.ObterPedidoCanal(ctx, id)
		})
	def(b, &mcp.Tool{Name: "resumo_perguntas_canais", Description: "Resume a caixa de perguntas e mensagens dos canais de venda: perguntas sem resposta, atrasadas além da meta de 24 h, o prazo da mais antiga, mensagens pós-venda novas e conversas aguardando resposta. Exige canais.perguntas.ver.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (canais.ResumoPerguntas, error) {
			return d.Canais.ResumoDePerguntas(ctx)
		})
	def(b, &mcp.Tool{Name: "listar_publicacoes_canais", Description: "Lista as 50 publicações de anúncios mais recentes (pendente, enviando, publicada com o código e o endereço do anúncio, ou falhou com o motivo e os campos a corrigir), por conta, produto ou estado. Para uma única publicação, use situacao_publicacao_canal. Exige canais.anuncios.ver ou canais.anuncios.publicar.", Annotations: ro},
		func(ctx context.Context, in ListarPublicacoesCanaisIn) (ItensOut[canais.Publicacao], error) {
			conta, err := uidOpcional(in.ContaID, "conta_id")
			if err != nil {
				return ItensOut[canais.Publicacao]{}, err
			}
			item, err := uidOpcional(in.ItemID, "item_id")
			if err != nil {
				return ItensOut[canais.Publicacao]{}, err
			}
			l, err := d.Canais.ListarPublicacoes(ctx, canais.FiltroPublicacoes{ContaID: conta, ItemID: item, Estado: in.Estado})
			return ItensOut[canais.Publicacao]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "ver_repasse_canal", Description: "Mostra um repasse de pedido de canal de venda: comissão, tarifa fixa e frete do vendedor, o líquido previsto, o que o canal liberou, a diferença e o estado. Exige canais.repasses.ver.", Annotations: ro},
		func(ctx context.Context, in RepasseCanalIDIn) (canais.RepasseCanal, error) {
			id, err := uid(in.RepasseID, "repasse_id")
			if err != nil {
				return canais.RepasseCanal{}, err
			}
			return d.Canais.ObterRepasse(ctx, id)
		})

	// Escritas que seguem a regra da classe (nada sai ao comprador)
	def(b, &mcp.Tool{Name: "sincronizar_conta_canal", Annotations: escrita, Description: "Enfileira a sincronização de uma conta de canal de venda agora (pedidos, perguntas e mensagens novos), sem aguardar o ciclo normal. Para reenviar estoque e preço de todos os anúncios use sincronizar_anuncio_canal apenas com conta_id. Exige canais.sincronizar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in ContaCanalIDIn) (SincronizarContaCanalOut, error) {
			id, err := uid(in.ContaID, "conta_id")
			if err != nil {
				return SincronizarContaCanalOut{}, err
			}
			err = d.Canais.SincronizarAgora(ctx, id)
			return SincronizarContaCanalOut{Enfileirado: err == nil}, err
		})
	def(b, &mcp.Tool{Name: "marcar_conversa_canal_lida", Annotations: escrita, Description: "Marca como lidas as mensagens de uma conversa pós-venda (não envia nada ao comprador). Não devolve dados. Exige canais.perguntas.ver; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in ConversaCanalIn) (struct{}, error) {
			conta, err := uid(in.ContaID, "conta_id")
			if err != nil {
				return struct{}{}, err
			}
			return struct{}{}, d.Canais.MarcarConversaLida(ctx, conta, in.Pacote)
		})
	def(b, &mcp.Tool{Name: "salvar_resposta_rapida_canal", Annotations: escrita, Description: "Cadastra uma resposta rápida de perguntas e mensagens dos canais (sem id) ou edita a que já existe (com id) e devolve a resposta; recusa texto com telefone, e-mail ou endereço de site. Não envia nada a ninguém. Exige canais.perguntas.responder; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in SalvarRespostaRapidaCanalIn) (canais.RespostaRapida, error) {
			dados := canais.RespostaRapidaIn{Titulo: in.Titulo, Texto: in.Texto}
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return canais.RespostaRapida{}, err
			}
			if id == uuid.Nil {
				return d.Canais.CriarRespostaRapida(ctx, dados)
			}
			return d.Canais.EditarRespostaRapida(ctx, id, dados)
		})
	def(b, &mcp.Tool{Name: "excluir_resposta_rapida_canal", Annotations: destrutiva, Description: "Exclui uma resposta rápida dos canais de venda. Não devolve dados. Exige canais.perguntas.responder; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in RespostaRapidaCanalIDIn) (struct{}, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return struct{}{}, err
			}
			return struct{}{}, d.Canais.ExcluirRespostaRapida(ctx, id)
		})
	def(b, &mcp.Tool{Name: "pausar_anuncio_canal", Annotations: escrita, Description: "Pausa (ou retoma) a sincronização de um anúncio: pausado, ele não recebe mais estoque nem preço do Nitrous (o anúncio continua no ar no canal). Devolve o anúncio. Para pausar vários use lote_anuncios_canais. Exige canais.anuncios.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in PausarAnuncioCanalIn) (canais.AnuncioCanal, error) {
			id, err := uid(in.AnuncioID, "anuncio_id")
			if err != nil {
				return canais.AnuncioCanal{}, err
			}
			return d.Canais.PausarSincronizacao(ctx, id, in.Pausada)
		})
	def(b, &mcp.Tool{Name: "salvar_regras_anuncio_canal", Annotations: escrita, Description: "Define as regras de um anúncio de canal de venda: enviar estoque, enviar preço, preço fixo e quantidade fixa (a margem mínima da conta continua valendo). Não envia nada ao canal: para reenviar use sincronizar_anuncio_canal. Devolve o anúncio. Exige canais.anuncios.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in SalvarRegrasAnuncioCanalIn) (canais.AnuncioCanal, error) {
			id, err := uid(in.AnuncioID, "anuncio_id")
			if err != nil {
				return canais.AnuncioCanal{}, err
			}
			return d.Canais.SalvarRegrasAnuncio(ctx, id, canais.RegrasAnuncioIn{EnviaEstoque: in.EnviaEstoque, EnviaPreco: in.EnviaPreco, PrecoFixo: in.PrecoFixo, QtdFixa: in.QtdFixa})
		})
	def(b, &mcp.Tool{Name: "importar_anuncios_canais", Annotations: escrita, Description: "Enfileira a importação dos anúncios de uma conta: o Nitrous lista os anúncios no canal e vincula cada um ao produto pelo SKU (código ou código de barras). Exige canais.anuncios.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in ContaCanalIDIn) (SincronizarContaCanalOut, error) {
			id, err := uid(in.ContaID, "conta_id")
			if err != nil {
				return SincronizarContaCanalOut{}, err
			}
			err = d.Canais.ImportarAnuncios(ctx, id)
			return SincronizarContaCanalOut{Enfileirado: err == nil}, err
		})
	def(b, &mcp.Tool{Name: "importar_liberacoes_canais", Annotations: escrita, Description: "Importa o relatório de liberações do Mercado Pago (texto CSV, até 5 MB): as linhas novas são incluídas no extrato da conta bancária escolhida (a Conciliação) e cada liberação é vinculada ao repasse do pedido; reenviar o mesmo arquivo não duplica nada. Devolve o resumo (linhas lidas, vinculadas a pedidos e divergentes). Exige canais.repasses.conciliar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in ImportarLiberacoesCanaisIn) (canais.RelatorioLiberacoes, error) {
			conta, err := uid(in.ContaBancariaID, "conta_bancaria_id")
			if err != nil {
				return canais.RelatorioLiberacoes{}, err
			}
			return d.Canais.ImportarLiberacoes(ctx, canais.ImportarLiberacoesIn{ContaBancariaID: conta, Nome: in.NomeArquivo, Conteudo: []byte(in.Conteudo)})
		})

	// Só pela aprovação de uma pessoa, mesmo com a classe em «liberar» (exigeAprovacao no catálogo; a ferramenta recusa fora do canal da aprovação).
	if b.aprov == nil {
		return
	}
	def(b, &mcp.Tool{Name: "lote_anuncios_canais", Annotations: destrutiva, Description: "Aplica a mesma ação a de 1 a 200 anúncios: estoque ou preco reenviam ao canal (o preço pela regra, sujeito à margem mínima), pausar suspende o envio de estoque e preço e retomar volta a enviar. Cada anúncio é independente: os que não puderem ser processados (sem vínculo, pausado, sem acesso) são retornados em «recusas». A ação pausar só é executada após a aprovação de uma pessoa na fila de aprovações, mesmo com a classe liberada. Exige canais.anuncios.editar; exige aprovação humana quando o agente usa a chave de API (mcp:write)."},
		func(ctx context.Context, in LoteAnunciosCanaisIn) (canais.ResultadoLoteAnuncios, error) {
			if in.Acao == "pausar" {
				if err := soPelaAprovacao(ctx); err != nil {
					return canais.ResultadoLoteAnuncios{}, err
				}
			}
			textos, err := in.validar()
			if err != nil {
				return canais.ResultadoLoteAnuncios{}, err
			}
			ids, err := idsCanais("anuncio_ids", textos)
			if err != nil {
				return canais.ResultadoLoteAnuncios{}, err
			}
			return d.Canais.LoteAnuncios(ctx, canais.AcaoLoteAnuncios{IDs: ids, Acao: in.Acao})
		})
	def(b, &mcp.Tool{Name: "conciliar_repasse_canal", Annotations: destrutiva, Description: "Concilia o repasse de um pedido de canal com o extrato: registra a baixa da conta a receber da venda com o valor integral e lança a diferença como tarifa, vinculando à linha de crédito do extrato (desfazer, apenas na Conciliação). Movimenta valores: o agente apenas solicita e a conciliação ocorre quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada. Devolve o repasse. Exige canais.repasses.conciliar."},
		func(ctx context.Context, in ConciliarRepasseCanalIn) (canais.RepasseCanal, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return canais.RepasseCanal{}, err
			}
			id, err := uid(in.RepasseID, "repasse_id")
			if err != nil {
				return canais.RepasseCanal{}, err
			}
			linha, err := uidPonteiro(in.ExtratoLinhaID, "extrato_linha_id")
			if err != nil {
				return canais.RepasseCanal{}, err
			}
			return d.Canais.ConciliarRepasse(ctx, id, canais.ConciliarRepasseIn{ExtratoLinhaID: linha, ConfirmarDiferenca: in.ConfirmarDiferenca, ConfirmarMaquininha: in.ConfirmarMaquininha})
		})
}
