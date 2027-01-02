package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/canais"
	"nitrous/api/internal/dadosexemplo"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
)

// P-01b: escrita pelo MCP com aprovação humana. Toda ferramenta que grava entra aqui, com a classe (o que a empresa liga,
// pede ou bloqueia), o risco e o título que a pessoa lê na fila de aprovações. Ferramenta nova que grava sem entrada aqui
// cai em «sistema», com risco médio (e o teste TestEscritasCatalogadas reprova até ela ganhar uma entrada).
var catalogoEscritas = map[string]aprovacaomcp.Escrita{}

// permissaoPorArgs: a permissão do pedido que depende dos argumentos (SEG-52), no molde de riscoPorArgs; o catálogo guarda a forma geral,
// usada pelos testes do catálogo, e quem decide na chamada é a função.
var permissaoPorArgs = map[string]func(json.RawMessage) string{}

// permissaoPorTipo serve às ferramentas de lançamento em que o argumento «tipo» escolhe o lado e o service confere a permissão daquele lado:
// quem só vê contas a pagar não abre pedido sobre uma conta a receber. Sem «tipo» válido exige os dois lados (a ferramenta recusa de qualquer jeito).
func permissaoPorTipo(perm func(tipo string) string) func(json.RawMessage) string {
	return func(raw json.RawMessage) string {
		var in struct {
			Tipo string `json:"tipo"`
		}
		if json.Unmarshal(raw, &in) == nil && (in.Tipo == financeiro.Pagar || in.Tipo == financeiro.Receber) {
			return perm(in.Tipo)
		}
		return perm(financeiro.Pagar) + "&" + perm(financeiro.Receber)
	}
}

// permBaixarLado é o que Baixar e BaixarLote conferem (exigir com «baixar»): dar baixa e ver o lado.
func permBaixarLado(tipo string) string { return "financeiro.baixar&financeiro." + tipo + ".ver" }

// editarPagarOuReceber: o «editar» quando o lado não dá para exigir (ver permEditarLado).
const editarPagarOuReceber = "financeiro.pagar.editar|financeiro.receber.editar"

// permEditarLado é o que Atualizar e Cancelar conferem (SEG-53): o «editar» do lado. «financeiro.receber.editar» está fora dos escopos do
// agente de propósito (perms/escopos_cobranca_contato.go): exigi-lo fecharia a fila de aprovação para toda conta a receber. Nesse lado vale o
// «editar» de qualquer um dos dois, mais o «ver» a receber: chave que só enxerga contas a pagar não abre pedido sobre uma a receber.
func permEditarLado(tipo string) string {
	if tipo == financeiro.Receber {
		return editarPagarOuReceber + "&financeiro.receber.ver"
	}
	return "financeiro." + tipo + ".editar"
}

// permExcluirLado é o que Excluir confere.
func permExcluirLado(tipo string) string { return "financeiro." + tipo + ".excluir" }

// permEnviarDocumentoLado é o que EnviarDocumento confere: editar o lado e, em Documento, ver o lado.
func permEnviarDocumentoLado(tipo string) string {
	return permEditarLado(tipo) + "&financeiro." + tipo + ".ver"
}

// permLoteNotas é o que CriarLoteNotas confere (exigirPermissoesLote): criar notas e ver vendas; emitir só quando o lote transmite à SEFAZ.
func permLoteNotas(emitir bool) string {
	perm := "fiscal.notas.criar&vendas.vendas.ver"
	if emitir {
		perm += "&fiscal.notas.emitir"
	}
	return perm
}

// verPagarOuReceber: o «ver» do lado do lançamento, quando o lado depende do argumento ou do registro (conta a pagar ou a receber).
const verPagarOuReceber = "financeiro.pagar.ver|financeiro.receber.ver"

func init() {
	e := func(classe, risco, nome, titulo string) {
		catalogoEscritas[nome] = aprovacaomcp.Escrita{Nome: nome, Classe: classe, Risco: risco, Titulo: titulo}
	}
	e("sistema", aprovacaomcp.RiscoBaixo, "salvar_preferencias_notificacao", "Desativar o e-mail dos avisos da pessoa (ativação somente pela tela)")
	e("sistema", aprovacaomcp.RiscoAlto, "publicar_comunicado", "Publicar comunicado para a equipe (aviso no sino e push de quem aceitou)")
	exigeAprovacao("publicar_comunicado") // LX-12: sai para pessoas de verdade (sino e push)
	exigePermissaoParaPedir("comunicados.publicar", "publicar_comunicado")
	// DEMO-01: cria ou apaga dezenas de registros de uma vez (clientes, produtos, vendas, contas): sempre uma pessoa aprova; a remoção não tem ferramenta (apagar cadastros não é do escopo do agente)
	e("sistema", aprovacaomcp.RiscoMedio, "carregar_dados_exemplo", "Carregar dados de exemplo (20 produtos, 10 clientes, 2 fornecedores, vendas e contas dos últimos 30 dias)")
	exigeAprovacao("carregar_dados_exemplo")
	exigePermissaoParaPedir(strings.Join(dadosexemplo.PermissoesCarga(), "&"), "carregar_dados_exemplo")
	for _, papel := range []string{"cliente", "fornecedor", "transportadora"} {
		e("cadastros", aprovacaomcp.RiscoBaixo, "criar_"+papel, "Criar "+papel)
		e("cadastros", aprovacaomcp.RiscoBaixo, "atualizar_"+papel, "Alterar "+papel)
	}
	e("cadastros", aprovacaomcp.RiscoMedio, "definir_situacao_venda_cliente", "Liberar, colocar em espera ou bloquear um cliente para vendas")
	for _, tipo := range []string{"produto", "servico"} {
		nome := map[string]string{"produto": "produto", "servico": "serviço"}[tipo]
		e("cadastros", aprovacaomcp.RiscoBaixo, "criar_"+tipo, "Criar "+nome)
		e("cadastros", aprovacaomcp.RiscoMedio, "atualizar_"+tipo, "Alterar "+nome+" (preço, fiscal, estoque)")
	}
	e("cadastros", aprovacaomcp.RiscoAlto, "definir_regras_venda_funcionario", "Alterar as regras de venda de um funcionário (mínimo, preço travado, parcelas, formas, tabelas)")
	catalogoEscritas["mesclar_cadastros"] = aprovacaomcp.Escrita{
		Nome: "mesclar_cadastros", Classe: "cadastros", Risco: aprovacaomcp.RiscoAlto,
		Titulo: "Mesclar dois cadastros duplicados (irreversível)", ExigeAprovacao: true,
	}
	exigePermissaoParaPedir(cadastros.PermMesclar+"&"+strings.Join(permsEditarPapeis(), "|"), "mesclar_cadastros") // o service exige as duas (exigeMesclar)
	e("cadastros", aprovacaomcp.RiscoBaixo, "registrar_precos_concorrente", "Registrar preços de concorrentes")
	e("cadastros", aprovacaomcp.RiscoBaixo, "cadastrar_produto_da_nfe", "Cadastrar produto a partir da NF-e")
	e("cadastros", aprovacaomcp.RiscoBaixo, "servico_uso_consumo", "Obter o serviço Uso e consumo")
	e("cadastros", aprovacaomcp.RiscoBaixo, "servico_ativo_imobilizado", "Obter o serviço Ativo imobilizado")
	e("cadastros", aprovacaomcp.RiscoMedio, "salvar_embalagem_produto", "Criar ou alterar embalagem de produto")
	e("cadastros", aprovacaomcp.RiscoMedio, "excluir_embalagem_produto", "Excluir embalagem de produto")
	// Opções auxiliares de Cadastros e de Itens (MCP-02): cadastros de apoio; excluir tira a opção das telas.
	for _, o := range []struct{ nome, rotulo string }{
		{"tipo_contato", "tipo de contato"}, {"tipo_endereco", "tipo de endereço"}, {"campo_extra", "campo extra"},
		{"unidade", "unidade de medida"}, {"grupo_produtos", "grupo de produtos"}, {"grade", "grade de variações"}, {"modelo_etiqueta", "modelo de etiqueta"},
	} {
		e("cadastros", aprovacaomcp.RiscoBaixo, "salvar_"+o.nome, "Criar ou alterar "+o.rotulo)
		risco, titulo := aprovacaomcp.RiscoMedio, "Excluir "+o.rotulo
		switch o.nome {
		case "grupo_produtos":
			risco, titulo = aprovacaomcp.RiscoAlto, "Excluir grupo de produtos (os itens ficam sem grupo e sem a configuração dele)"
		case "campo_extra":
			risco, titulo = aprovacaomcp.RiscoAlto, "Excluir campo extra (exclui os valores já salvos nos cadastros)"
		}
		if o.nome != "grade" { // a ferramenta que exclui grade é a em massa, excluir_grades
			e("cadastros", risco, "excluir_"+o.nome, titulo)
		}
	}
	e("cadastros", aprovacaomcp.RiscoMedio, "excluir_grades", "Excluir grades de variações em massa")
	e("cadastros", aprovacaomcp.RiscoMedio, "salvar_tabela_preco", "Criar ou alterar valor de venda (tabela de preço)")
	e("cadastros", aprovacaomcp.RiscoAlto, "excluir_tabela_preco", "Excluir valor de venda (tabela de preço) e os preços nela")
	// MCP-42: cupons, promoções e regras de preço mudam o preço das próximas vendas (não as já feitas); nada sai a uma pessoa de fora nem sincroniza com canal.
	e("cadastros", aprovacaomcp.RiscoMedio, "salvar_cupom", "Criar ou alterar cupom de desconto (altera o preço das próximas vendas)")
	e("cadastros", aprovacaomcp.RiscoBaixo, "excluir_cupom", "Excluir cupom de desconto que nunca foi usado")
	e("cadastros", aprovacaomcp.RiscoMedio, "salvar_promocao", "Criar ou alterar promoção de preço (altera o preço das próximas vendas)")
	e("cadastros", aprovacaomcp.RiscoMedio, "excluir_promocao", "Excluir promoção de preço (as próximas vendas deixam de recebê-la)")
	e("cadastros", aprovacaomcp.RiscoMedio, "salvar_regra_preco", "Criar ou alterar regra de preço de uma tabela (altera o preço das próximas vendas)")
	e("cadastros", aprovacaomcp.RiscoMedio, "excluir_regra_preco", "Excluir regra de preço de uma tabela")
	e("cadastros", aprovacaomcp.RiscoBaixo, "salvar_alternativo_item", "Vincular ou alterar item alternativo")
	e("cadastros", aprovacaomcp.RiscoBaixo, "excluir_alternativo_item", "Desfazer vínculo de item alternativo")
	e("cadastros", aprovacaomcp.RiscoMedio, "definir_preco_fornecedor_item", "Definir preço, desconto e vigência do produto num fornecedor")
	catalogoEscritas["aplicar_reajuste_precos"] = aprovacaomcp.Escrita{
		Nome: "aplicar_reajuste_precos", Classe: "cadastros", Risco: aprovacaomcp.RiscoMedio,
		Titulo: "Reajustar preços de muitos produtos de uma vez", ExigeAprovacao: true,
	}
	e("cadastros", aprovacaomcp.RiscoBaixo, "salvar_tag_item", "Criar ou renomear tag de produto")
	e("cadastros", aprovacaomcp.RiscoBaixo, "marcar_tags_item", "Marcar as tags de um produto")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "criar_orcamento", "Criar orçamento")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "criar_venda", "Criar venda")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "atualizar_orcamento", "Alterar orçamento")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "atualizar_venda", "Alterar venda")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "criar_revisao_orcamento", "Guardar uma revisão do orçamento")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "salvar_modelo_pedido", "Criar ou alterar modelo de orçamento ou de venda")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "excluir_modelo_pedido", "Excluir modelo de orçamento ou de venda")
	e("vendas_compras", aprovacaomcp.RiscoAlto, "enviar_pedidos_para_assinatura", "Enviar o link de e-Assinatura aos clientes de orçamentos ou vendas")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "gerar_venda", "Gerar venda a partir do orçamento")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "recompra_venda", "Refazer pedido (gera orçamento a partir da venda)")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "alterar_situacao_pedido", "Mudar a situação de um pedido")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "registrar_devolucao", "Registrar devolução de venda")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "prorrogar_vale", "Prorrogar a validade de um vale-compra")
	e("vendas_compras", aprovacaomcp.RiscoAlto, "fechar_comissoes", "Fechar comissões de um período (gera contas a pagar)")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "lancar_compra", "Lançar compra")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "registrar_devolucao_compra", "Registrar devolução de compra")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "criar_cotacao", "Criar cotação")
	// MCP-46: cotações. Atualizar e excluir mexem só na cotação; gerar compras cria compras em rascunho (sem estoque nem financeiro); enviar manda e-mail de verdade ao fornecedor.
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "atualizar_cotacao", "Alterar cotação")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "excluir_cotacoes", "Excluir cotações (os links dos fornecedores são desativados)")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "gerar_compras_da_cotacao", "Gerar compras em rascunho a partir das respostas de uma cotação")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "enviar_cotacao", "Enviar a cotação por e-mail aos fornecedores")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "criar_entrega", "Montar carga de entrega")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "criar_cargas", "Montar as cargas de entrega do dia")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "salvar_separacao_entrega", "Registrar a separação de uma carga de entrega")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "otimizar_rota_entrega", "Otimizar a rota de uma carga de entrega")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "reordenar_entrega", "Alterar a ordem das paradas de uma carga de entrega")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "cancelar_entrega", "Cancelar carga de entrega")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "criar_veiculo_entrega", "Cadastrar veículo de entrega")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "editar_veiculo_entrega", "Editar veículo de entrega")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "remover_veiculo_entrega", "Remover veículo de entrega")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "salvar_avisos_entregas", "Ativar ou editar os avisos ao cliente das entregas")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "salvar_regra_frete", "Criar ou alterar regra de frete próprio")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "excluir_regra_frete", "Excluir regra de frete próprio")
	e("estoque", aprovacaomcp.RiscoBaixo, "fazer_ajuste_estoque", "Ajustar estoque")
	e("estoque", aprovacaomcp.RiscoBaixo, "abrir_contagem", "Abrir contagem de estoque")
	e("estoque", aprovacaomcp.RiscoBaixo, "anotar_lista_espera", "Registrar cliente na lista de espera de um produto")
	e("estoque", aprovacaomcp.RiscoBaixo, "registrar_leitura_contagem", "Registrar quantidade contada numa contagem de estoque")
	e("estoque", aprovacaomcp.RiscoBaixo, "pedir_recontagem", "Pedir recontagem de produtos")
	e("estoque", aprovacaomcp.RiscoAlto, "fechar_contagem", "Fechar contagem e lançar os ajustes no estoque")
	e("estoque", aprovacaomcp.RiscoAlto, "desfazer_contagem", "Desfazer contagem de estoque (estorna os ajustes)")
	e("estoque", aprovacaomcp.RiscoBaixo, "cancelar_contagem", "Cancelar contagem de estoque aberta")
	e("estoque", aprovacaomcp.RiscoMedio, "transferir_estoque", "Transferir estoque entre lojas")
	e("estoque", aprovacaomcp.RiscoMedio, "receber_transferencia", "Receber transferência em trânsito na loja de destino")
	e("estoque", aprovacaomcp.RiscoMedio, "registrar_recebimento_compra", "Registrar recebimento de compra")
	e("estoque", aprovacaomcp.RiscoAlto, "estornar_recebimento_compra", "Estornar recebimento de compra")
	e("estoque", aprovacaomcp.RiscoBaixo, "registrar_previsao_compra", "Registrar previsão de entrega da compra")
	e("estoque", aprovacaomcp.RiscoAlto, "enviar_pedido_compra", "Enviar o pedido de compra ao fornecedor")
	e("estoque", aprovacaomcp.RiscoMedio, "gerar_compras_reposicao", "Gerar compras de reposição")
	e("estoque", aprovacaomcp.RiscoAlto, "reavaliar_custo_produto", "Reavaliar o custo de um produto na loja")
	// MCP-53: Estoque por operação. Nenhuma sempre espera uma pessoa: seguem a regra da classe, como fazer_ajuste_estoque e transferir_estoque
	// (zerar o estoque da loja e aprovar diferença de contagem ficam fora do MCP, em operacaoAceita).
	e("estoque", aprovacaomcp.RiscoMedio, "registrar_perda_estoque", "Registrar perda ou descarte de estoque (registra saída no saldo da loja)")
	e("estoque", aprovacaomcp.RiscoBaixo, "salvar_motivo_perda_estoque", "Criar ou alterar motivo de perda de estoque")
	e("estoque", aprovacaomcp.RiscoMedio, "excluir_motivo_perda_estoque", "Excluir motivo de perda de estoque")
	e("estoque", aprovacaomcp.RiscoBaixo, "aceitar_contagem_ciclica", "Aceitar a rodada da contagem cíclica e abrir a contagem")
	e("estoque", aprovacaomcp.RiscoMedio, "salvar_config_contagem_ciclica", "Ativar ou ajustar a contagem cíclica da loja")
	e("estoque", aprovacaomcp.RiscoBaixo, "marcar_avisado_lista_espera", "Registrar que o cliente foi avisado, na lista de espera de um produto")
	e("estoque", aprovacaomcp.RiscoBaixo, "cancelar_lista_espera", "Cancelar o registro na lista de espera de um produto")
	e("estoque", aprovacaomcp.RiscoMedio, "atualizar_lote", "Corrigir fabricação e validade de um lote (altera a ordem de saída FEFO e o bloqueio de vencido)")
	e("estoque", aprovacaomcp.RiscoMedio, "cancelar_transferencia", "Cancelar transferência em trânsito (a mercadoria retorna à loja de origem)")
	e("cadastros", aprovacaomcp.RiscoMedio, "enviar_portal_cliente", "Enviar o portal do cliente (link seguro) por e-mail ou WhatsApp")
	e("estoque", aprovacaomcp.RiscoAlto, "reavaliar_custos_lote", "Reavaliar o custo de vários produtos de uma vez")
	e("financeiro", aprovacaomcp.RiscoMedio, "criar_lancamento", "Criar conta a pagar ou a receber")
	e("financeiro", aprovacaomcp.RiscoMedio, "baixar_lancamento", "Baixar conta a pagar ou a receber")
	e("financeiro", aprovacaomcp.RiscoMedio, "duplicar_lancamento", "Duplicar conta a pagar ou a receber")
	e("financeiro", aprovacaomcp.RiscoMedio, "ajustar_lancamentos_em_massa", "Ajustar contas a pagar ou a receber em massa (categoria, centro de custo, vencimento, situação)")
	e("financeiro", aprovacaomcp.RiscoBaixo, "registrar_contato_cobranca", "Registrar na conta a receber que o cliente já foi cobrado (sem enviar mensagem)")
	e("financeiro", aprovacaomcp.RiscoMedio, "salvar_condicao_pagamento", "Criar ou alterar condição de pagamento (prazos, parcelas, desconto por antecipação, padrão)")
	e("financeiro", aprovacaomcp.RiscoMedio, "definir_orcamento_despesas", "Definir o orçamento de despesas de uma categoria no ano")
	e("financeiro", aprovacaomcp.RiscoAlto, "registrar_adiantamento_fornecedor", "Pagar adiantado a um fornecedor (o dinheiro sai da conta)")
	e("financeiro", aprovacaomcp.RiscoMedio, "registrar_adiantamento_cliente", "Registrar adiantamento do cliente (gera crédito)")
	e("financeiro", aprovacaomcp.RiscoAlto, "devolver_adiantamento_cliente", "Devolver adiantamento ao cliente em dinheiro")
	e("financeiro", aprovacaomcp.RiscoBaixo, "salvar_regra_conciliacao", "Salvar regra de conciliação bancária")
	e("financeiro", aprovacaomcp.RiscoMedio, "conciliar_lote_extrato", "Conciliar extrato bancário em lote")
	e("financeiro", aprovacaomcp.RiscoMedio, "enviar_boleto_email", "Enviar boleto ao cliente por e-mail")
	e("financeiro", aprovacaomcp.RiscoAlto, "emitir_boleto_inter", "Emitir boleto com Pix pelo Banco Inter")
	e("financeiro", aprovacaomcp.RiscoMedio, "consultar_cobranca_inter", "Consultar boleto no Banco Inter (baixa o pagamento confirmado)")
	e("financeiro", aprovacaomcp.RiscoMedio, "enviar_documento_lancamento", "Enviar recibo ou fatura por e-mail ao cliente")
	e("financeiro", aprovacaomcp.RiscoMedio, "criar_link_pagamento", "Criar link de pagamento do Mercado Pago (Pix e cartão)")
	e("financeiro", aprovacaomcp.RiscoBaixo, "importar_extrato_inter", "Importar o extrato do Banco Inter para a conciliação")
	e("financeiro", aprovacaomcp.RiscoAlto, "emitir_boleto_itau", "Emitir boleto com Pix pelo Itaú")
	e("financeiro", aprovacaomcp.RiscoMedio, "consultar_cobranca_itau", "Consultar boleto no Itaú (baixa o pagamento confirmado)")
	e("financeiro", aprovacaomcp.RiscoBaixo, "importar_extrato_itau", "Importar o extrato do Itaú para a conciliação")
	e("financeiro", aprovacaomcp.RiscoAlto, "emitir_boleto_c6", "Emitir boleto com Pix pelo C6 Bank")
	e("financeiro", aprovacaomcp.RiscoMedio, "depositar_cheque", "Depositar cheque recebido")
	e("financeiro", aprovacaomcp.RiscoAlto, "devolver_cheque", "Devolver cheque (reabre a parcela do cliente)")
	e("financeiro", aprovacaomcp.RiscoMedio, "consultar_cobranca_c6", "Consultar boleto no C6 Bank (baixa o pagamento confirmado)")
	e("financeiro", aprovacaomcp.RiscoBaixo, "importar_extrato_c6", "Importar o extrato do C6 Bank para a conciliação")
	e("financeiro", aprovacaomcp.RiscoAlto, "emitir_boleto_bb", "Emitir boleto com Pix pelo Banco do Brasil")
	e("financeiro", aprovacaomcp.RiscoMedio, "consultar_cobranca_bb", "Consultar boleto no Banco do Brasil (baixa o pagamento confirmado)")
	e("financeiro", aprovacaomcp.RiscoBaixo, "importar_extrato_bb", "Importar o extrato do Banco do Brasil para a conciliação")
	e("financeiro", aprovacaomcp.RiscoAlto, "emitir_boleto_sicoob", "Emitir boleto com Pix pelo Sicoob")
	e("financeiro", aprovacaomcp.RiscoMedio, "consultar_cobranca_sicoob", "Consultar boleto no Sicoob (baixa o pagamento confirmado)")
	e("financeiro", aprovacaomcp.RiscoBaixo, "importar_extrato_sicoob", "Importar o extrato do Sicoob para a conciliação")
	e("financeiro", aprovacaomcp.RiscoAlto, "emitir_boleto_bradesco", "Emitir boleto com Pix pelo Bradesco")
	e("financeiro", aprovacaomcp.RiscoMedio, "consultar_cobranca_bradesco", "Consultar boleto no Bradesco (baixa o pagamento confirmado)")
	e("financeiro", aprovacaomcp.RiscoBaixo, "importar_extrato_bradesco", "Importar o extrato do Bradesco para a conciliação")
	e("financeiro", aprovacaomcp.RiscoAlto, "emitir_boleto_sicredi", "Emitir boleto com Pix pelo Sicredi")
	e("financeiro", aprovacaomcp.RiscoMedio, "consultar_cobranca_sicredi", "Consultar boleto no Sicredi (baixa o pagamento confirmado)")
	e("financeiro", aprovacaomcp.RiscoBaixo, "importar_extrato_sicredi", "Importar o extrato do Sicredi para a conciliação")
	e("financeiro", aprovacaomcp.RiscoAlto, "desfazer_lote_conciliacao", "Desfazer lote de conciliação bancária")
	e("sistema", aprovacaomcp.RiscoBaixo, "salvar_relatorio_personalizado", "Salvar ou alterar um relatório personalizado")
	e("sistema", aprovacaomcp.RiscoBaixo, "excluir_relatorio_personalizado", "Excluir um relatório personalizado")
	e("sistema", aprovacaomcp.RiscoAlto, "atualizar_loja", "Alterar dados de uma loja")
	e("sistema", aprovacaomcp.RiscoAlto, "criar_loja", "Criar uma loja nova na empresa")
	e("sistema", aprovacaomcp.RiscoAlto, "enviar_promocao", "Enviar promoção por e-mail")
	e("sistema", aprovacaomcp.RiscoBaixo, "criar_rascunho_promocao", "Criar rascunho de promoção")
	e("sistema", aprovacaomcp.RiscoMedio, "salvar_avisos_email", "Alterar os avisos por e-mail")
	e("sistema", aprovacaomcp.RiscoMedio, "criar_webhook", "Criar webhook")
	e("sistema", aprovacaomcp.RiscoAlto, "desligar_webhook", "Desativar webhook")
	e("fiscal", aprovacaomcp.RiscoMedio, "gerar_nfe_devolucao", "Gerar rascunho de NF-e de devolução")
	e("fiscal", aprovacaomcp.RiscoAlto, "emitir_nfe", "Emitir NF-e")
	e("fiscal", aprovacaomcp.RiscoAlto, "emitir_nfe_contingencia_svc", "Emitir NF-e pelo servidor reserva (SVC)")
	e("fiscal", aprovacaomcp.RiscoAlto, "emitir_mdfe", "Emitir MDF-e (só homologação)")
	e("fiscal", aprovacaomcp.RiscoAlto, "gerar_notas_em_lote", "Gerar e emitir notas de várias vendas")
	e("fiscal", aprovacaomcp.RiscoMedio, "cancelar_lote_notas", "Cancelar as notas pendentes de um lote")
	e("fiscal", aprovacaomcp.RiscoAlto, "repetir_lote_notas", "Tentar novamente as notas rejeitadas de um lote")
	e("fiscal", aprovacaomcp.RiscoAlto, "cancelar_nfe", "Cancelar NF-e")
	catalogoEscritas["cancelar_nfce_por_substituicao"] = aprovacaomcp.Escrita{
		Nome: "cancelar_nfce_por_substituicao", Classe: "fiscal", Risco: aprovacaomcp.RiscoAlto,
		Titulo: "Cancelar NFC-e por substituição", ExigeAprovacao: true,
	}
	e("fiscal", aprovacaomcp.RiscoAlto, "conciliar_nfe", "Conciliar NF-e com a SEFAZ")
	e("fiscal", aprovacaomcp.RiscoAlto, "emitir_nfse", "Emitir NFS-e")
	e("fiscal", aprovacaomcp.RiscoAlto, "enviar_nfse_email", "Enviar NFS-e por e-mail ao tomador")
	e("fiscal", aprovacaomcp.RiscoAlto, "substituir_nfse", "Criar a NFS-e substituta de uma nota aprovada")
	exigeAprovacao("substituir_nfse")
	e("fiscal", aprovacaomcp.RiscoMedio, "criar_nota_servico", "Criar nota de serviço")
	e("fiscal", aprovacaomcp.RiscoMedio, "emitir_nfse_de_recebimento", "Criar rascunho de NFS-e de uma conta a receber")
	// MCP-62: rascunhos de NFS-e (nada vai à Sefin); seguem a regra da classe, como criar_nota_servico.
	e("fiscal", aprovacaomcp.RiscoMedio, "gerar_nfse_de_venda", "Criar rascunho de NFS-e com os serviços de uma venda")
	e("fiscal", aprovacaomcp.RiscoMedio, "atualizar_nota_servico", "Alterar rascunho de nota de serviço (substitui os dados)")
	// MCP-62: atividade de serviço é opção auxiliar do fiscal (código de tributação e ISS das notas novas): como natureza e tributação, sempre espera uma pessoa.
	e("fiscal", aprovacaomcp.RiscoAlto, "criar_atividade_servico", "Criar atividade de serviço (código de tributação e alíquota de ISS)")
	e("fiscal", aprovacaomcp.RiscoAlto, "atualizar_atividade_servico", "Alterar atividade de serviço (código de tributação e alíquota de ISS)")
	e("fiscal", aprovacaomcp.RiscoAlto, "excluir_atividade_servico", "Excluir atividade de serviço")
	exigeAprovacao("criar_atividade_servico", "atualizar_atividade_servico", "excluir_atividade_servico")
	// MCP-64: rascunhos de NF-e e NFC-e (nada vai à SEFAZ) seguem a regra da classe, como gerar_nfe_devolucao; o e-mail ao cliente e as mudanças em cadastro (como natureza e tributação) sempre esperam uma pessoa.
	e("fiscal", aprovacaomcp.RiscoMedio, "criar_nota_fiscal", "Criar rascunho de NF-e ou NFC-e")
	e("fiscal", aprovacaomcp.RiscoMedio, "gerar_nota_fiscal_de_venda", "Criar rascunho de NF-e ou NFC-e de uma venda")
	e("fiscal", aprovacaomcp.RiscoMedio, "gerar_nfe_de_transferencia", "Criar rascunho de NF-e de uma transferência entre lojas")
	e("fiscal", aprovacaomcp.RiscoAlto, "enviar_nota_fiscal_email", "Enviar NF-e ou NFC-e por e-mail ao cliente")
	e("fiscal", aprovacaomcp.RiscoAlto, "atualizar_intermediador", "Alterar intermediador da NF-e (altera também os rascunhos)")
	e("fiscal", aprovacaomcp.RiscoAlto, "excluir_intermediador", "Excluir intermediador da NF-e")
	e("fiscal", aprovacaomcp.RiscoAlto, "excluir_transacao_pagamento", "Excluir transação de pagamento")
	exigeAprovacao("enviar_nota_fiscal_email", "atualizar_intermediador", "excluir_intermediador", "excluir_transacao_pagamento")
	// nota-55: a regra por NCM muda o imposto de vários produtos; alterar e excluir sempre esperam uma pessoa.
	e("fiscal", aprovacaomcp.RiscoAlto, "criar_regra_ncm", "Cadastrar regra fiscal por NCM (altera o imposto dos produtos do NCM)")
	e("fiscal", aprovacaomcp.RiscoAlto, "atualizar_regra_ncm", "Alterar regra fiscal por NCM (altera o imposto dos produtos do NCM)")
	e("fiscal", aprovacaomcp.RiscoAlto, "excluir_regra_ncm", "Excluir regra fiscal por NCM")
	exigeAprovacao("criar_regra_ncm", "atualizar_regra_ncm", "excluir_regra_ncm")
	e("fiscal", aprovacaomcp.RiscoBaixo, "salvar_modelo_email_fiscal", "Alterar texto de e-mail das notas")
	e("fiscal", aprovacaomcp.RiscoMedio, "manifestar_nota_compra", "Manifestar nota de compra")
	e("fiscal", aprovacaomcp.RiscoMedio, "receber_xml_nota_compra", "Receber XML de nota de compra")
	e("fiscal", aprovacaomcp.RiscoMedio, "importar_xml_nfse", "Importar XML de NFS-e")
	// NFSR-01: a conta a pagar sai pelo mesmo caminho do lançamento comum (financeiro.CriarEmTx), então vale o risco de criar_lancamento.
	e("financeiro", aprovacaomcp.RiscoMedio, "lancar_conta_pagar_nfse_recebida", "Lançar a conta a pagar de uma NFS-e recebida")
	// Agenda (AG-01..AG-06): só mexe nos itens da própria pessoa; nada que toque dinheiro, estoque ou nota.
	e("sistema", aprovacaomcp.RiscoBaixo, "criar_compromisso", "Criar compromisso na agenda")
	e("sistema", aprovacaomcp.RiscoBaixo, "criar_tarefa", "Criar tarefa na agenda")
	e("sistema", aprovacaomcp.RiscoBaixo, "criar_lembrete", "Criar lembrete na agenda")
	e("sistema", aprovacaomcp.RiscoBaixo, "agendar_retorno", "Agendar retorno a um cliente")
	e("sistema", aprovacaomcp.RiscoBaixo, "concluir_item_agenda", "Concluir tarefa ou retorno da agenda")
	e("sistema", aprovacaomcp.RiscoBaixo, "responder_convite_agenda", "Aceitar ou recusar tarefa atribuída ou convite da agenda")
	e("sistema", aprovacaomcp.RiscoBaixo, "alterar_item_agenda", "Alterar ou reagendar um item da agenda")
	e("sistema", aprovacaomcp.RiscoBaixo, "reabrir_item_agenda", "Reabrir tarefa ou retorno concluído da agenda")
	e("sistema", aprovacaomcp.RiscoBaixo, "adiar_item_agenda", "Adiar o aviso de um item da agenda")
	e("sistema", aprovacaomcp.RiscoMedio, "atribuir_item_agenda", "Atribuir uma tarefa ou convidar pessoas da empresa (elas são avisadas no sino)")
	e("sistema", aprovacaomcp.RiscoMedio, "excluir_item_agenda", "Excluir um item da agenda (a série inteira, se for recorrente e o escopo for todas)")
	e("cadastros", aprovacaomcp.RiscoMedio, "atualizar_situacao_prospeccao", "Atualizar a situação de uma prospecção")
	e("cadastros", aprovacaomcp.RiscoMedio, "converter_prospeccao_em_cliente", "Converter prospecção em cliente da carteira do vendedor")
	e("cadastros", aprovacaomcp.RiscoBaixo, "criar_lead", "Registrar um lead (prospecção sem visita; vai ao vendedor da região)")
	exigePermissaoParaPedir("prospeccao.editar", "criar_lead")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "montar_rota_visita", "Montar a rota de visita de um vendedor")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "editar_rota_visita", "Alterar o nome e os clientes de uma rota de visita")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "cancelar_rota_visita", "Cancelar uma rota de visita (as visitas feitas ficam no histórico)")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "julgar_visita_contestada", "Decidir uma visita contestada de vendedor")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "registrar_visita", "Registrar a visita de um vendedor a um cliente")
	// CH: mensagens a clientes por WhatsApp (saem para pessoas de verdade: risco alto).
	e("vendas_compras", aprovacaomcp.RiscoAlto, "enviar_pedido_whatsapp", "Enviar orçamento ou pedido (PDF) ao cliente por WhatsApp")
	e("sistema", aprovacaomcp.RiscoAlto, "responder_conversa", "Responder a um cliente por WhatsApp")
	exigeAprovacao("enviar_pedido_whatsapp", "responder_conversa")
	exigePermissaoParaPedir("vendas.orcamentos.editar|vendas.vendas.editar", "enviar_pedido_whatsapp") // SEG-45
	exigePermissaoParaPedir(mensageria.PermConversasResponder, "responder_conversa")
	e("sistema", aprovacaomcp.RiscoAlto, "apagar_arquivos_sem_cadastro", "Excluir os arquivos antigos de números sem cadastro") // CONV-57a
	exigeAprovacao("apagar_arquivos_sem_cadastro")
	exigePermissaoParaPedir(mensageria.PermConversasResponder, "apagar_arquivos_sem_cadastro")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "registrar_resultado_visita", "Registrar o resultado e o check-out de uma visita")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "gerar_roteiro_semana", "Gerar o roteiro da semana de um vendedor pela frequência dos clientes")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "definir_metas_vendedor", "Definir as metas e os bônus de um vendedor no mês")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "criar_oportunidade", "Abrir uma oportunidade de venda para um cliente")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "mover_oportunidade", "Mudar a etapa de uma oportunidade (ganha ou perdida)")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "inscrever_em_cadencia", "Aplicar uma cadência de contato a um cliente, prospecção ou oportunidade")
	exigeAprovacao("inscrever_em_cadencia") // CRM-G04: abre uma sequência de contatos com clientes; sempre espera uma pessoa
	// LINK-01: a permissão acompanha o tipo do documento (permissaoDoPedidoDeLink); o catálogo guarda a forma geral.
	for _, l := range []struct{ nome, titulo string }{{"gerar_link_publico", "Gerar um novo link público de um documento (o anterior é desativado)"}, {"cancelar_link_publico", "Cancelar o link público de um documento"}} {
		e("sistema", aprovacaomcp.RiscoMedio, l.nome, l.titulo)
		exigePermissaoParaPedir(permissoesDoLink(), l.nome)
		permissaoPorArgs[l.nome] = permissaoDoPedidoDeLink
	}
	e("sistema", aprovacaomcp.RiscoMedio, "gerar_pacote_contador", "Gerar o pacote do contador (ZIP de XML do mês)")
	e("sistema", aprovacaomcp.RiscoAlto, "enviar_pacote_contador", "Enviar o pacote do contador por e-mail a um contador")
	e("sistema", aprovacaomcp.RiscoAlto, "reenviar_pacote_contador", "Reenviar o pacote do contador por e-mail ao mesmo contador")
	e("fiscal", aprovacaomcp.RiscoMedio, "criar_intermediador", "Cadastrar intermediador da NF-e")
	e("fiscal", aprovacaomcp.RiscoMedio, "criar_transacao_pagamento", "Registrar transação de pagamento para o vínculo da NF-e")
	e("fiscal", aprovacaomcp.RiscoAlto, "vincular_pagamento_nota", "Vincular transação de pagamento a NF-e autorizada")
	e("fiscal", aprovacaomcp.RiscoAlto, "cancelar_vinculo_pagamento_nota", "Cancelar vínculo de pagamento de uma NF-e")
	e("fiscal", aprovacaomcp.RiscoMedio, "conferir_vinculo_pagamento_nota", "Conferir vínculo de pagamento pendente com a SEFAZ")
	e("fiscal", aprovacaomcp.RiscoAlto, "rodar_homologacao", "Executar a homologação fiscal")
	e("fiscal", aprovacaomcp.RiscoAlto, "salvar_simples_rtc", "Alterar regime do IBS/CBS e atividade do Simples")
	e("fiscal", aprovacaomcp.RiscoAlto, "salvar_numeracao_producao", "Alterar a série e o próximo número de Produção da NF-e e da NFC-e")
	e("sistema", aprovacaomcp.RiscoAlto, "iniciar_migracao_gestaoclick_api", "Migrar dados do GestãoClick pela API")
	e("sistema", aprovacaomcp.RiscoBaixo, "iniciar_conferencia_migracao", "Conferir a migração do GestãoClick (completa, grava o relatório)")
	e("sistema", aprovacaomcp.RiscoMedio, "vincular_anuncio_canal", "Vincular um anúncio de canal de venda a um produto")
	e("sistema", aprovacaomcp.RiscoMedio, "sincronizar_anuncio_canal", "Reenviar estoque e preço de anúncios ao canal de venda")
	e("sistema", aprovacaomcp.RiscoAlto, "publicar_anuncio_canal", "Publicar um produto como anúncio novo no canal de venda")
	e("sistema", aprovacaomcp.RiscoBaixo, "importar_pedidos_canais", "Importar pedidos de um canal de venda")
	e("fiscal", aprovacaomcp.RiscoAlto, "faturar_pedido_canal", "Emitir a NF-e de pedidos dos canais de venda e enviá-la ao canal")
	e("sistema", aprovacaomcp.RiscoMedio, "enviar_nfe_ao_canal", "Enviar a NF-e autorizada de um pedido ao canal de venda")
	e("sistema", aprovacaomcp.RiscoBaixo, "gerar_etiquetas_canais", "Gerar as etiquetas de envio dos pedidos dos canais de venda")
	e("sistema", aprovacaomcp.RiscoBaixo, "marcar_etiquetas_impressas_canais", "Marcar como impressas as etiquetas de um lote dos canais de venda")
	e("sistema", aprovacaomcp.RiscoMedio, "responder_pergunta_canal", "Responder uma pergunta de comprador num anúncio de canal de venda (a resposta é pública)")
	e("sistema", aprovacaomcp.RiscoMedio, "enviar_mensagem_canal", "Enviar uma mensagem pós-venda ao comprador de um canal de venda")
	e("sistema", aprovacaomcp.RiscoBaixo, "atualizar_repasses_canais", "Consultar no canal as tarifas e liberações dos pedidos")
	// SEG-38: sai algo de verdade a uma pessoa de fora ou a um canal público: sempre espera uma pessoa, mesmo com a classe em «liberar» (regra 9).
	exigeAprovacao("enviar_pacote_contador", "reenviar_pacote_contador", "enviar_portal_cliente", "enviar_documento_lancamento", "enviar_nfse_email",
		"enviar_mensagem_canal", "responder_pergunta_canal", "publicar_anuncio_canal", "enviar_nfe_ao_canal", "enviar_boleto_email")
	// DUP-239: mandar a promoção por e-mail também sempre espera uma pessoa; a chave sem a permissão de enviar não abre pedido (a ferramenta recusa).
	exigeAprovacao("enviar_promocao")
	// MCP-46: o e-mail da cotação vai a fornecedores de fora, com o link de resposta.
	exigeAprovacao("enviar_cotacao")
	// COM-01: o pedido de compra vai por e-mail (e WhatsApp) ao fornecedor de fora, com o link de confirmação.
	exigeAprovacao("enviar_pedido_compra")
	exigePermissaoParaPedir("marketing.promocoes.enviar", "enviar_promocao")
	e("sistema", aprovacaomcp.RiscoMedio, "gerar_catalogo", "Gerar o link público de um catálogo de produtos com preços")
	exigeAprovacao("gerar_catalogo")                                   // expõe preços a quem está fora da empresa: sempre espera uma pessoa (regra 9)
	exigePermissaoParaPedir("itens.produtos.editar", "gerar_catalogo") // a mesma do service: gerar o link expõe preços a quem está fora da empresa
	e("fiscal_consulta", aprovacaomcp.RiscoBaixo, "checar_homologacao", "Verificar a homologação fiscal")
	e("fiscal_consulta", aprovacaomcp.RiscoBaixo, "consultar_nfe", "Consultar NF-e na SEFAZ")
	e("fiscal_consulta", aprovacaomcp.RiscoMedio, "consultar_mdfe", "Consultar MDF-e na SEFAZ e atualizar o manifesto")
	e("fiscal_consulta", aprovacaomcp.RiscoBaixo, "consultar_nfse", "Consultar NFS-e")
	e("fiscal_consulta", aprovacaomcp.RiscoBaixo, "consultar_compras_sefaz", "Consultar notas de compra na SEFAZ")
	// Marketing e portal do contador: entravam como «sistema, médio» pelo padrão; agora têm classe, risco e título próprios (MCP-01).
	e("sistema", aprovacaomcp.RiscoBaixo, "bloquear_emails_promocoes", "Bloquear endereços para as promoções")
	e("sistema", aprovacaomcp.RiscoMedio, "liberar_bloqueio_promocoes", "Liberar o bloqueio de um endereço para as promoções")
	e("sistema", aprovacaomcp.RiscoMedio, "registrar_consentimento_email", "Registrar a revogação de consentimento de e-mail de um cliente")
	e("sistema", aprovacaomcp.RiscoBaixo, "salvar_publico_promocao", "Salvar um público de promoção")
	e("cadastros", aprovacaomcp.RiscoBaixo, "salvar_etiqueta_cliente", "Criar ou renomear uma etiqueta de clientes")
	e("cadastros", aprovacaomcp.RiscoMedio, "excluir_etiqueta_cliente", "Excluir uma etiqueta de clientes e os vínculos dela")
	e("cadastros", aprovacaomcp.RiscoBaixo, "vincular_etiquetas_cliente", "Alterar as etiquetas de um cliente")
	// MCP-54: Marketing por operação. Pausar e cancelar param ou desfazem um envio (risco médio) e seguem a regra da classe; o e-mail de teste
	// e a retomada de um envio pausado fazem sair e-mail de verdade, então sempre esperam uma pessoa (como enviar_promocao), e a chave sem
	// marketing.promocoes.enviar não abre pedido.
	e("sistema", aprovacaomcp.RiscoBaixo, "atualizar_promocao_email", "Editar o rascunho de uma promoção por e-mail (nada é enviado)")
	e("sistema", aprovacaomcp.RiscoBaixo, "duplicar_promocao_email", "Copiar uma promoção por e-mail para um novo rascunho")
	e("sistema", aprovacaomcp.RiscoMedio, "excluir_promocao_email", "Excluir o rascunho de uma promoção por e-mail")
	e("sistema", aprovacaomcp.RiscoMedio, "pausar_promocao_email", "Pausar o envio de uma promoção por e-mail")
	e("sistema", aprovacaomcp.RiscoMedio, "retomar_promocao_email", "Retomar o envio de uma promoção por e-mail pausada")
	e("sistema", aprovacaomcp.RiscoMedio, "cancelar_promocao_email", "Cancelar o envio de uma promoção por e-mail (o que não foi enviado não será enviado)")
	e("sistema", aprovacaomcp.RiscoMedio, "enviar_teste_promocao_email", "Enviar o e-mail de teste de uma promoção a até 5 endereços")
	e("sistema", aprovacaomcp.RiscoBaixo, "salvar_campanha_marketing", "Cadastrar ou alterar uma campanha de marketing e os custos dela (alimenta o ROI)")
	// CRM-G13: jornadas por gatilho. Ativar liga um envio diário de e-mail de verdade (sempre espera uma pessoa, como enviar_promocao); desativar
	// só para e cancela a fila e salvar não envia nada: os dois seguem a regra da classe. A chave sem a permissão do service não abre pedido.
	e("sistema", aprovacaomcp.RiscoBaixo, "salvar_jornada_email", "Criar ou alterar uma jornada de e-mail por gatilho (criada desativada; nada é enviado)")
	e("sistema", aprovacaomcp.RiscoAlto, "ativar_jornada_email", "Ativar uma jornada de e-mail por gatilho (passa a enviar e-mails diariamente)")
	e("sistema", aprovacaomcp.RiscoMedio, "desativar_jornada_email", "Desativar uma jornada de e-mail e cancelar o que ela tem na fila")
	exigeAprovacao("ativar_jornada_email")
	exigePermissaoParaPedir("marketing.promocoes.editar", "salvar_jornada_email")
	exigePermissaoParaPedir("marketing.promocoes.enviar", "ativar_jornada_email", "desativar_jornada_email")
	exigeAprovacao("enviar_teste_promocao_email", "retomar_promocao_email")
	exigePermissaoParaPedir("marketing.promocoes.enviar", "enviar_teste_promocao_email", "retomar_promocao_email")
	e("sistema", aprovacaomcp.RiscoMedio, "contador_gerar_pacote", "Gerar o pacote de XML do mês pelo portal do contador")
	e("sistema", aprovacaomcp.RiscoMedio, "contador_gerar_exportacao", "Gerar a exportação contábil pelo portal do contador")
	e("sistema", aprovacaomcp.RiscoMedio, "contador_gerar_exportacao_layout", "Gerar a exportação do Domínio ou da Alterdata pelo portal do contador")
	e("sistema", aprovacaomcp.RiscoMedio, "contador_salvar_config_exportacao", "Salvar os códigos do contador para os layouts do Domínio e da Alterdata")
	e("sistema", aprovacaomcp.RiscoMedio, "contador_gerar_sped", "Gerar o SPED pelo portal do contador")
	e("sistema", aprovacaomcp.RiscoAlto, "contador_fechar_periodo", "Fechar o mês da empresa pelo portal do contador")
	e("sistema", aprovacaomcp.RiscoBaixo, "contador_criar_pendencia", "Abrir uma pendência para o contador responder")
	e("sistema", aprovacaomcp.RiscoBaixo, "contador_responder_pendencia", "Responder uma pendência do contador")
	e("sistema", aprovacaomcp.RiscoMedio, "contador_resolver_pendencia", "Marcar uma pendência do contador como resolvida")
	e("sistema", aprovacaomcp.RiscoMedio, "contador_salvar_depara", "Salvar o de-para contábil (contas e históricos) da empresa")
	e("sistema", aprovacaomcp.RiscoBaixo, "contador_marcar_sped_validado", "Registrar que o SPED foi validado no PVA")
	e("sistema", aprovacaomcp.RiscoMedio, "contador_gerar_efd_contribuicoes", "Gerar a EFD Contribuições (PIS e COFINS) do mês")
	// Vendas: opções auxiliares (MCP-04). Situação mexe em estoque, financeiro, nota e mensagem dos pedidos: risco alto.
	e("vendas_compras", aprovacaomcp.RiscoAlto, "salvar_situacao_pedido", "Criar ou alterar situação de orçamento ou venda (define baixa de estoque, contas a receber, nota e mensagem)")
	e("vendas_compras", aprovacaomcp.RiscoAlto, "excluir_situacao_pedido", "Excluir situação de orçamento ou venda")
	// Situação de pedido sempre pede aprovação humana, mesmo com a classe em «liberar» (mesmo mecanismo da NFC-e por substituição).
	for _, n := range []string{"salvar_situacao_pedido", "excluir_situacao_pedido"} {
		x := catalogoEscritas[n]
		x.ExigeAprovacao = true
		catalogoEscritas[n] = x
	}
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "ordenar_situacoes_pedido", "Reordenar as situações de orçamento ou venda")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "salvar_canal_venda", "Criar ou alterar canal de venda")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "excluir_canal_venda", "Excluir canal de venda")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "salvar_forma_pagamento", "Criar ou alterar forma de pagamento")
	e("vendas_compras", aprovacaomcp.RiscoAlto, "excluir_forma_pagamento", "Excluir forma de pagamento")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "salvar_mensagem_venda", "Criar ou alterar mensagem de orçamento ou venda")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "excluir_mensagem_venda", "Excluir mensagem de orçamento ou venda")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "salvar_motivo_perda", "Criar ou alterar motivo de perda de orçamento")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "excluir_motivo_perda", "Excluir motivo de perda de orçamento")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "salvar_config_vendas", "Alterar as configurações de vendas (estoque negativo, venda abaixo do custo, impressão)")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "salvar_numeracao_vendas", "Definir a numeração de orçamentos e vendas")
	// Estoque: opções auxiliares e compras (MCP-03)
	e("estoque", aprovacaomcp.RiscoMedio, "salvar_situacao_compra", "Criar ou alterar situação de compra (define o que lança no estoque e no financeiro)")
	e("estoque", aprovacaomcp.RiscoMedio, "excluir_situacao_compra", "Excluir situação de compra")
	e("estoque", aprovacaomcp.RiscoBaixo, "ordenar_situacoes_compra", "Reordenar as situações de compra")
	e("estoque", aprovacaomcp.RiscoBaixo, "salvar_centro_custo", "Criar ou alterar centro de custo")
	e("estoque", aprovacaomcp.RiscoMedio, "excluir_centro_custo", "Excluir centro de custo")
	e("estoque", aprovacaomcp.RiscoBaixo, "salvar_modelo_email_compra", "Alterar modelo de e-mail de cotação ou de compra")
	e("estoque", aprovacaomcp.RiscoMedio, "salvar_config_estoque", "Alterar as configurações de estoque (custo, lote, estoque negativo, conferência cega)")
	e("estoque", aprovacaomcp.RiscoMedio, "salvar_numeracao_estoque", "Definir a numeração de cotações, compras, ajustes e transferências")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "atualizar_compra", "Alterar compra (produtos ou serviços)")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "trocar_situacao_compra", "Alterar a situação de uma compra (lança ou estorna estoque e financeiro)")
	e("vendas_compras", aprovacaomcp.RiscoAlto, "excluir_compras", "Excluir compras (estorna o estoque lançado)")
	// Financeiro: opções auxiliares, contas fixas e transferências (MCP-05); o que move dinheiro é risco alto
	e("financeiro", aprovacaomcp.RiscoBaixo, "salvar_conta_plano", "Criar ou alterar conta do plano de contas")
	e("financeiro", aprovacaomcp.RiscoMedio, "excluir_conta_plano", "Excluir conta do plano de contas")
	e("financeiro", aprovacaomcp.RiscoBaixo, "salvar_categoria_dre", "Criar ou alterar categoria da DRE e as contas vinculadas a ela")
	e("financeiro", aprovacaomcp.RiscoMedio, "excluir_categoria_dre", "Excluir categoria da DRE")
	e("financeiro", aprovacaomcp.RiscoBaixo, "ordenar_categorias_dre", "Reordenar as categorias da DRE")
	e("financeiro", aprovacaomcp.RiscoAlto, "salvar_conta_bancaria", "Criar ou alterar conta bancária (chave Pix, saldo inicial, regras de conciliação)")
	e("financeiro", aprovacaomcp.RiscoMedio, "excluir_conta_bancaria", "Excluir conta bancária")
	e("financeiro", aprovacaomcp.RiscoAlto, "salvar_situacao_financeiro", "Criar ou alterar situação de lançamento (define o que conta como quitado)")
	e("financeiro", aprovacaomcp.RiscoMedio, "excluir_situacao_financeiro", "Excluir situação de lançamento")
	e("financeiro", aprovacaomcp.RiscoBaixo, "ordenar_situacoes_financeiro", "Reordenar as situações de lançamento")
	e("financeiro", aprovacaomcp.RiscoAlto, "salvar_forma_financeiro", "Criar ou alterar forma de pagamento (conta, taxas, confirmação automática)")
	e("financeiro", aprovacaomcp.RiscoMedio, "excluir_forma_financeiro", "Excluir forma de pagamento")
	e("financeiro", aprovacaomcp.RiscoMedio, "salvar_tabela_rateio", "Criar ou alterar tabela de rateio")
	e("financeiro", aprovacaomcp.RiscoMedio, "excluir_tabela_rateio", "Excluir tabela de rateio")
	e("financeiro", aprovacaomcp.RiscoBaixo, "salvar_modelo_email_financeiro", "Alterar modelo de e-mail do Financeiro")
	e("financeiro", aprovacaomcp.RiscoBaixo, "salvar_config_financeiro", "Alterar as configurações financeiras")
	e("financeiro", aprovacaomcp.RiscoMedio, "salvar_numeracao_financeiro", "Definir a numeração dos lançamentos")
	e("financeiro", aprovacaomcp.RiscoAlto, "salvar_conta_fixa", "Criar ou alterar conta fixa a pagar (já gera a primeira fatura)")
	e("financeiro", aprovacaomcp.RiscoAlto, "excluir_conta_fixa", "Excluir conta fixa a pagar")
	e("financeiro", aprovacaomcp.RiscoAlto, "pausar_conta_fixa", "Pausar conta fixa a pagar")
	e("financeiro", aprovacaomcp.RiscoAlto, "reativar_conta_fixa", "Reativar conta fixa a pagar")
	e("financeiro", aprovacaomcp.RiscoAlto, "gerar_fatura_conta_fixa", "Gerar agora a próxima fatura de uma conta fixa (cria conta a pagar)")
	e("financeiro", aprovacaomcp.RiscoAlto, "gerar_faturas_contas_fixas", "Gerar as faturas de todas as contas fixas que atingiram a data")
	e("financeiro", aprovacaomcp.RiscoAlto, "transferir_entre_contas", "Transferir dinheiro entre contas bancárias")
	e("financeiro", aprovacaomcp.RiscoAlto, "excluir_transferencia_contas", "Desfazer transferência entre contas (estorna as baixas)")
	// Dinheiro se move (transferências, faturas de contas fixas), muda de destino (chave Pix da conta) ou decide o que nasce quitado (situação que quita, forma com confirmação automática): sempre pede uma pessoa, mesmo com a classe em «liberar».
	for _, n := range []string{"transferir_entre_contas", "excluir_transferencia_contas", "salvar_conta_fixa", "excluir_conta_fixa", "gerar_fatura_conta_fixa", "gerar_faturas_contas_fixas", "salvar_conta_bancaria", "salvar_forma_financeiro", "salvar_situacao_financeiro"} {
		x := catalogoEscritas[n]
		x.ExigeAprovacao = true
		catalogoEscritas[n] = x
	}
	// Fiscal: tributações, naturezas e configuração da NFS-e (MCP-06). Definem o que a nota calcula e o CFOP que leva: risco alto e sempre pedem uma pessoa, mesmo com a classe em «liberar».
	e("fiscal", aprovacaomcp.RiscoAlto, "salvar_tributacao", "Criar ou alterar grupo de tributação (regras de ICMS, IPI, PIS, COFINS e ST das notas)")
	e("fiscal", aprovacaomcp.RiscoAlto, "excluir_tributacao", "Excluir grupo de tributação")
	e("fiscal", aprovacaomcp.RiscoAlto, "salvar_natureza", "Criar ou alterar natureza de operação (CFOP, grupo de tributação, finalidade)")
	e("fiscal", aprovacaomcp.RiscoAlto, "excluir_natureza", "Excluir natureza de operação")
	e("fiscal", aprovacaomcp.RiscoAlto, "salvar_config_emissao_servicos", "Alterar a configuração da NFS-e (ambiente, série, regime, natureza, numeração da DPS)")
	exigeAprovacao("salvar_tributacao", "excluir_tributacao", "salvar_natureza", "excluir_natureza", "salvar_config_emissao_servicos")
	// Integrações, preços dos concorrentes e migração do GestãoClick (MCP-07b). Credenciais nunca passam pelo agente (exceções em
	// mcpparidade/dominios_test.go). Gravar de verdade uma migração (iniciar e retomar) sempre pede uma pessoa.
	e("sistema", aprovacaomcp.RiscoBaixo, "registrar_sugestao_integracao", "Sugerir uma integração (avisa o administrador do produto)")
	e("cadastros", aprovacaomcp.RiscoBaixo, "criar_concorrente", "Cadastrar concorrente no monitor de preços")
	e("cadastros", aprovacaomcp.RiscoBaixo, "atualizar_concorrente", "Renomear, ativar ou desativar concorrente do monitor de preços")
	e("cadastros", aprovacaomcp.RiscoMedio, "ligar_produto_concorrente", "Vincular produto de concorrente a um item do cadastro (entra na comparação de preços)")
	e("cadastros", aprovacaomcp.RiscoBaixo, "descartar_envio_concorrente", "Descartar envio de preços de concorrente sem gravar")
	e("sistema", aprovacaomcp.RiscoMedio, "cancelar_migracao_gestaoclick_api", "Cancelar a migração do GestãoClick em andamento")
	e("sistema", aprovacaomcp.RiscoAlto, "retomar_migracao_gestaoclick_api", "Retomar a migração do GestãoClick (grava cadastros, saldos e contas)")
	e("sistema", aprovacaomcp.RiscoMedio, "salvar_mapa_migracao_gestaoclick", "Vincular as lojas do GestãoClick às lojas do Nitrous")
	e("sistema", aprovacaomcp.RiscoBaixo, "testar_conexao_migracao_gestaoclick", "Testar a conexão com a API do GestãoClick")
	// cancelar_migracao e descartar_envio não são travadas: só param ou descartam o que ainda não aconteceu (nada já gravado se perde; a migração retoma de onde parou).
	exigeAprovacao("retomar_migracao_gestaoclick_api", "iniciar_migracao_gestaoclick_api")
	// MCP-48: a permissão que o service de cada ferramenta já exige (o perms.Require do método que ela chama). A chave sem ela não abre
	// pedido de aprovação que a pessoa aprovaria e a ferramenta recusaria: passa direto e recebe o erro de sempre. Onde o service muda a
	// permissão pelos argumentos (criar ou editar pelo id, pagar ou receber pelo tipo), vale «a|b»: só barra a chave que não tem nenhuma.
	// SEG-51: entra tudo o que o service exige, inclusive o «ver» do escopo mcp:read (grupo de «&»), mas só o que ele confere antes de gravar ou
	// enviar, com quaisquer argumentos: quem não passa aqui vai direto à ferramenta, sem pedido, e uma exigência a mais deixaria gravar sem aprovação.
	// Por isso fica de fora o «ver» de enviar_nfse_email (só confere quando há anexo).
	exigePermissaoParaPedir("estoque.cotacoes.editar", "enviar_cotacao")
	exigePermissaoParaPedir("estoque.compras.editar", "enviar_pedido_compra")
	exigePermissaoParaPedir(pacote.Permissao, "enviar_pacote_contador", "reenviar_pacote_contador") // o «ver» do reenvio já vem dela (permVer aceita a própria)
	exigePermissaoParaPedir("cadastros.clientes.editar|financeiro.receber.editar", "enviar_portal_cliente")
	exigePermissaoParaPedir(editarPagarOuReceber+"&"+verPagarOuReceber, "enviar_documento_lancamento")
	exigePermissaoParaPedir("financeiro.boletos.editar&financeiro.receber.ver", "enviar_boleto_email") // BOL-01: o que o service exige (exigirEnvioBoleto)
	exigePermissaoParaPedir("fiscal.nfse.emitir|fiscal.nfse.editar", "enviar_nfse_email")
	exigePermissaoParaPedir("fiscal.nfse.criar", "gerar_nfse_de_venda")
	exigePermissaoParaPedir("fiscal.compras.ver&financeiro.pagar.criar", "lancar_conta_pagar_nfse_recebida") // NFSR-01: o service confere as duas antes de gravar
	exigePermissaoParaPedir("fiscal.auxiliares.criar|fiscal.auxiliares.editar", "criar_atividade_servico")   // MCP-65: criar aceita «criar» ou «editar»
	exigePermissaoParaPedir("fiscal.auxiliares.editar", "atualizar_atividade_servico", "excluir_atividade_servico")
	exigePermissaoParaPedir("fiscal.nfse.editar", "atualizar_nota_servico")
	// MCP-64 e SEG-51: as permissões que o service de cada uma confere; gerar de venda ou de transferência lê a origem, e o envio lê a nota antes.
	exigePermissaoParaPedir("fiscal.notas.criar", "criar_nota_fiscal")
	exigePermissaoParaPedir("fiscal.notas.criar&vendas.vendas.ver", "gerar_nota_fiscal_de_venda")
	exigePermissaoParaPedir("fiscal.notas.criar&estoque.transferencias.ver", "gerar_nfe_de_transferencia")
	exigePermissaoParaPedir("fiscal.notas.ver&"+notas.PermEnviarEmail, "enviar_nota_fiscal_email")
	exigePermissaoParaPedir("fiscal.auxiliares.editar", "atualizar_intermediador", "atualizar_regra_ncm", "salvar_modelo_email_fiscal")
	exigePermissaoParaPedir("fiscal.auxiliares.criar", "criar_regra_ncm")
	exigePermissaoParaPedir("fiscal.auxiliares.excluir", "excluir_regra_ncm")
	exigePermissaoParaPedir("fiscal.auxiliares.excluir", "excluir_intermediador", "excluir_transacao_pagamento")
	exigePermissaoParaPedir(canais.PermPerguntasResponder, "enviar_mensagem_canal", "responder_pergunta_canal")
	exigePermissaoParaPedir(canais.PermAnunciosPublicar, "publicar_anuncio_canal")
	exigePermissaoParaPedir(canais.PermPedidosFaturar, "enviar_nfe_ao_canal")
	exigePermissaoParaPedir("fiscal.auxiliares.criar|fiscal.auxiliares.editar", "salvar_tributacao", "salvar_natureza")
	exigePermissaoParaPedir("fiscal.auxiliares.excluir", "excluir_tributacao", "excluir_natureza")
	exigePermissaoParaPedir("fiscal.auxiliares.editar", "salvar_config_emissao_servicos")
	exigePermissaoParaPedir("migracao.executar", "retomar_migracao_gestaoclick_api", "iniciar_migracao_gestaoclick_api", "iniciar_conferencia_migracao")
	// MCP-55: Financeiro (contas e relatórios) por operação. Editar e baixar em massa são risco médio (como baixar_lancamento); cancelar, excluir,
	// estornar a baixa e o adiantamento, e repassar o cheque a um fornecedor desfazem ou movem dinheiro de verdade: risco alto (como devolver_cheque).
	// Nenhuma é travada, só segue a regra da classe, menos o Pix da cobrança: sai e-mail ao cliente, então sempre espera uma pessoa (regra 9), e a
	// chave sem editar contas a pagar ou a receber não abre pedido. Cada uma pede a permissão que o service confere (lida no perms.Require do método);
	// anotar_lancamento só confere «ver», que o escopo mcp:write não leva (QUAL-52), e fica sem a permissão do pedido. excluir_cheque não existe: ver mcpparidade.
	e("financeiro", aprovacaomcp.RiscoMedio, "atualizar_lancamento", "Alterar conta a pagar ou a receber (substitui os dados)")
	e("financeiro", aprovacaomcp.RiscoAlto, "cancelar_lancamento", "Cancelar conta a pagar ou a receber (é removida dos totais)")
	e("financeiro", aprovacaomcp.RiscoAlto, "cancelar_confirmacao_lancamento", "Estornar a baixa de conta a pagar ou a receber (o lançamento retorna a em aberto)")
	e("financeiro", aprovacaomcp.RiscoAlto, "excluir_lancamentos", "Excluir contas a pagar ou a receber (exclui os lançamentos)")
	e("financeiro", aprovacaomcp.RiscoMedio, "baixar_lancamentos_em_massa", "Baixar o saldo inteiro de várias contas a pagar ou a receber")
	e("financeiro", aprovacaomcp.RiscoBaixo, "anotar_lancamento", "Anotar na conta a pagar ou a receber (nada é enviado)")
	e("financeiro", aprovacaomcp.RiscoMedio, "enviar_pix_conta_a_receber", "Enviar o Pix copia e cola da conta a receber por e-mail ao cliente")
	e("financeiro", aprovacaomcp.RiscoMedio, "enviar_link_pagamento_email", "Enviar o link de pagamento da conta a receber por e-mail ao cliente")
	e("financeiro", aprovacaomcp.RiscoMedio, "excluir_orcamento_despesas", "Excluir o orçamento de despesas de uma categoria")
	e("financeiro", aprovacaomcp.RiscoAlto, "estornar_adiantamento_fornecedor", "Estornar adiantamento a fornecedor (o valor retorna à conta)")
	e("financeiro", aprovacaomcp.RiscoMedio, "abater_adiantamento_fornecedor", "Abater adiantamento do fornecedor numa conta a pagar")
	e("financeiro", aprovacaomcp.RiscoBaixo, "registrar_cheque", "Registrar cheque recebido na carteira")
	e("financeiro", aprovacaomcp.RiscoMedio, "compensar_cheque", "Compensar cheque depositado (baixa a parcela)")
	e("financeiro", aprovacaomcp.RiscoBaixo, "reapresentar_cheque", "Reapresentar cheque devolvido (retorna à carteira)")
	e("financeiro", aprovacaomcp.RiscoAlto, "repassar_cheque", "Repassar cheque a um fornecedor (quita a conta a pagar dele)")
	exigeAprovacao("enviar_pix_conta_a_receber", "enviar_link_pagamento_email")
	exigePermissaoParaPedir(editarPagarOuReceber, "atualizar_lancamento", "cancelar_lancamento")
	exigePermissaoParaPedir("financeiro.pagar.excluir|financeiro.receber.excluir", "excluir_lancamentos")
	exigePermissaoParaPedir("financeiro.baixar&"+verPagarOuReceber, "cancelar_confirmacao_lancamento", "baixar_lancamentos_em_massa")
	exigePermissaoParaPedir("financeiro.baixar&financeiro.pagar.ver", "abater_adiantamento_fornecedor")
	exigePermissaoParaPedir(financeiro.PermEnviarPix+"&financeiro.receber.ver", "enviar_pix_conta_a_receber")  // o Pix é só de conta a receber: pagar.editar não abre pedido; editar contas a receber fica fora do escopo mcp:write, a cobrança entra (o service confere a mesma permissão: SEG-44)
	exigePermissaoParaPedir(financeiro.PermEnviarPix+"&financeiro.receber.ver", "enviar_link_pagamento_email") // o mesmo de enviar a cobrança
	exigePermissaoParaPedir("financeiro.orcamento.editar", "excluir_orcamento_despesas")
	exigePermissaoParaPedir("financeiro.pagar.criar&financeiro.baixar", "estornar_adiantamento_fornecedor")
	exigePermissaoParaPedir("financeiro.cheques.criar", "registrar_cheque")
	exigePermissaoParaPedir("financeiro.cheques.editar&financeiro.baixar", "compensar_cheque", "reapresentar_cheque", "repassar_cheque")
	// MCP-56: Itens por operação. Excluir um produto ou serviço e desfazer um reajuste não voltam e mexem em muitos dados: risco alto e sempre esperam uma pessoa,
	// mesmo com a classe em «liberar» (e a ferramenta recusa fora do canal da aprovação: soPelaAprovacao). O ajuste de preços em massa muda o valor de venda de
	// muitos itens, como o reajuste (aplicar_reajuste_precos): risco médio e também espera uma pessoa. Tag e ordem de fotos seguem a regra da classe.
	// A chave sem a permissão do service não abre pedido (quem aprova executa com a dele).
	e("cadastros", aprovacaomcp.RiscoAlto, "excluir_produto", "Excluir produto (e as variações e embalagens dele)")
	e("cadastros", aprovacaomcp.RiscoAlto, "excluir_servico", "Excluir serviço")
	e("cadastros", aprovacaomcp.RiscoAlto, "desfazer_reajuste_preco", "Desfazer um reajuste de preços (restaura os valores anteriores)")
	e("cadastros", aprovacaomcp.RiscoMedio, "ajustar_precos_em_massa", "Ajustar o valor de venda de muitos itens de uma tabela de preço")
	e("cadastros", aprovacaomcp.RiscoMedio, "excluir_tag_item", "Excluir tag de produto (remove os vínculos)")
	e("cadastros", aprovacaomcp.RiscoBaixo, "marcar_tags_em_massa_produtos", "Acrescentar ou retirar tags de vários produtos")
	e("cadastros", aprovacaomcp.RiscoBaixo, "gerar_codigo_item", "Gerar o próximo código interno ou de barras de produto")
	e("cadastros", aprovacaomcp.RiscoBaixo, "ordenar_fotos_item", "Reordenar as fotos de um produto ou serviço")
	exigeAprovacao("excluir_produto", "excluir_servico", "desfazer_reajuste_preco", "ajustar_precos_em_massa")
	exigePermissaoParaPedir("itens.produtos.excluir", "excluir_produto")
	exigePermissaoParaPedir("itens.servicos.excluir", "excluir_servico")
	exigePermissaoParaPedir("itens.produtos.editar", "desfazer_reajuste_preco", "ajustar_precos_em_massa", "excluir_tag_item", "marcar_tags_em_massa_produtos")
	// MCP-57: Vendas e orçamentos por operação. Mandar mensagem ao cliente (enviar_pedidos, regra 9), apagar documento (excluir_pedidos e o agrupar, que apaga os originais),
	// emitir ou cancelar vale-compra, mexer nas metas e desfazer o fechamento de comissões sempre esperam uma pessoa, mesmo com a classe em «liberar» (e a ferramenta recusa
	// fora do canal da aprovação: soPelaAprovacao). Excluir, emitir e cancelar vale e desfazer o fechamento são risco alto; copiar, restaurar revisão, enviar, agrupar e metas,
	// médio; anotar e motivo da perda, baixo. A chave sem a permissão do service não abre pedido (quem aprova executa com a dele). Desfazer o fechamento pede
	// vendas.comissoes.fechar, fora dos escopos do agente: fica sem permissão do pedido (excecoesDaPermissaoDoPedido, no teste), como o fechar_comissoes.
	e("vendas_compras", aprovacaomcp.RiscoAlto, "excluir_pedidos", "Excluir orçamentos ou vendas (a venda gerada de um orçamento volta a ser orçamento)")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "agrupar_vendas", "Agrupar vendas do mesmo cliente em uma nova (as originais são excluídas)")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "enviar_pedidos", "Enviar orçamentos ou vendas ao cliente por e-mail (ou registrar o envio por WhatsApp)")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "copiar_pedido", "Gerar a cópia de um orçamento ou de uma venda")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "anotar_pedido", "Anotar na venda ou no orçamento (nada é enviado)")
	e("vendas_compras", aprovacaomcp.RiscoBaixo, "registrar_motivo_perda_orcamento", "Registrar ou remover o motivo de perda de um orçamento")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "restaurar_revisao_orcamento", "Restaurar uma revisão antiga no orçamento (grava uma revisão nova)")
	e("vendas_compras", aprovacaomcp.RiscoAlto, "criar_vale_compra", "Emitir vale-compra avulso (crédito ao portador, vale dinheiro)")
	e("vendas_compras", aprovacaomcp.RiscoAlto, "cancelar_vale_compra", "Cancelar vale-compra (zera o saldo)")
	e("vendas_compras", aprovacaomcp.RiscoAlto, "resgatar_pontos_fidelidade", "Trocar pontos de fidelidade do cliente por vale-compra (crédito a favor dele)") // FID-01
	e("vendas_compras", aprovacaomcp.RiscoMedio, "criar_meta_venda", "Criar meta de venda (de uma loja ou de um vendedor)")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "atualizar_meta_venda", "Alterar meta de venda")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "excluir_meta_venda", "Excluir meta de venda")
	e("vendas_compras", aprovacaomcp.RiscoMedio, "copiar_metas_venda", "Copiar as metas de venda de um mês para outro")
	e("vendas_compras", aprovacaomcp.RiscoAlto, "desfazer_fechamento_comissoes", "Desfazer o fechamento de comissões (cancela a conta a pagar do vendedor)")
	exigeAprovacao("excluir_pedidos", "agrupar_orcamentos", "agrupar_vendas", "enviar_pedidos", "enviar_pedidos_para_assinatura", "criar_vale_compra", "cancelar_vale_compra", "resgatar_pontos_fidelidade", "criar_meta_venda", "atualizar_meta_venda",
		"excluir_meta_venda", "copiar_metas_venda", "desfazer_fechamento_comissoes", "definir_metas_vendedor")
	exigePermissaoParaPedir("vendas.orcamentos.excluir|vendas.vendas.excluir", "excluir_pedidos")
	exigePermissaoParaPedir("vendas.orcamentos.criar&vendas.orcamentos.excluir", "agrupar_orcamentos") // o service pede criar e excluir (Agrupar)
	exigePermissaoParaPedir("vendas.vendas.criar&vendas.vendas.excluir", "agrupar_vendas")
	exigePermissaoParaPedir("vendas.orcamentos.editar|vendas.vendas.editar", "enviar_pedidos", "enviar_pedidos_para_assinatura") // SEG-45: o envio pede editar a etapa
	exigePermissaoParaPedir("vendas.orcamentos.criar|vendas.vendas.criar", "copiar_pedido")
	exigePermissaoParaPedir("vendas.orcamentos.editar", "registrar_motivo_perda_orcamento", "restaurar_revisao_orcamento")
	exigePermissaoParaPedir("vendas.vales.criar", "criar_vale_compra")
	exigePermissaoParaPedir("marketing.fidelidade.resgatar", "resgatar_pontos_fidelidade")
	exigePermissaoParaPedir("vendas.vales.editar", "cancelar_vale_compra", "prorrogar_vale")
	exigePermissaoParaPedir("rotas.visitar", "registrar_resultado_visita")
	exigePermissaoParaPedir("rotas.visitar|rotas.editar", "gerar_roteiro_semana", "criar_oportunidade", "mover_oportunidade", "inscrever_em_cadencia")
	exigePermissaoParaPedir("vendas.metas.editar", "criar_meta_venda", "atualizar_meta_venda", "excluir_meta_venda", "copiar_metas_venda", "definir_metas_vendedor")
	// MCP-59: Financeiro (bancos, boletos e conciliação) por operação. Excluir o extrato importado e desfazer a conciliação de uma linha estornam baixas e
	// apagam histórico de dinheiro: risco alto e só pela fila, mesmo com a classe em «liberar» (exigeAprovacao). Conciliar, dividir e ignorar linha, criar o
	// lançamento da linha, consultar o Pix e o link no banco (baixam o recebimento), emitir o Pix pela API do banco e cancelar o link do Mercado Pago movem ou
	// criam cobrança: risco médio. Cada uma pede a permissão que o service confere e que cabe no escopo mcp:write (QUAL-52); o que exige permissão fora dele
	// (cancelar, protestar e conferir boleto, remessa, retorno, conexão e teste da API do banco, repasses do Mercado Pago) não virou ferramenta: mcpparidade.
	e("financeiro", aprovacaomcp.RiscoMedio, "salvar_config_boleto", "Configurar o boleto de uma forma de pagamento (banco, formato, carteira, convênio)")
	e("financeiro", aprovacaomcp.RiscoMedio, "emitir_pix_banco_api", "Criar cobrança Pix dinâmica no banco para uma conta a receber")
	e("financeiro", aprovacaomcp.RiscoMedio, "consultar_pix_banco_api", "Consultar Pix no banco (baixa o recebimento confirmado)")
	e("financeiro", aprovacaomcp.RiscoAlto, "excluir_extrato_bancario", "Excluir extrato bancário importado (exclui as linhas dele)")
	e("financeiro", aprovacaomcp.RiscoMedio, "conciliar_linha_extrato", "Conciliar linha do extrato com um lançamento (dá a baixa)")
	e("financeiro", aprovacaomcp.RiscoMedio, "criar_lancamento_linha_extrato", "Criar e baixar o lançamento de uma linha do extrato")
	e("financeiro", aprovacaomcp.RiscoMedio, "dividir_linha_extrato", "Conciliar uma linha do extrato com vários lançamentos (dá as baixas)")
	e("financeiro", aprovacaomcp.RiscoBaixo, "ignorar_linha_extrato", "Ignorar linha do extrato (é removida da fila de pendentes)")
	e("financeiro", aprovacaomcp.RiscoAlto, "desfazer_linha_extrato", "Desfazer conciliação de linha do extrato (estorna a baixa)")
	e("financeiro", aprovacaomcp.RiscoMedio, "excluir_regra_conciliacao", "Excluir regra de conciliação bancária")
	e("financeiro", aprovacaomcp.RiscoBaixo, "ordenar_regras_conciliacao", "Reordenar as regras de conciliação bancária")
	e("financeiro", aprovacaomcp.RiscoMedio, "cancelar_link_pagamento", "Cancelar link de pagamento do Mercado Pago")
	e("financeiro", aprovacaomcp.RiscoMedio, "consultar_link_pagamento", "Consultar link do Mercado Pago (baixa o recebimento confirmado)")
	exigeAprovacao("excluir_extrato_bancario", "desfazer_linha_extrato")
	exigePermissaoParaPedir("financeiro.auxiliares.editar&financeiro.boletos.ver|financeiro.auxiliares.ver", "salvar_config_boleto")
	exigePermissaoParaPedir("financeiro.receber.ver&financeiro.receber.criar|financeiro.receber.editar", "emitir_pix_banco_api")
	exigePermissaoParaPedir("financeiro.baixar&financeiro.receber.ver", "consultar_pix_banco_api", "consultar_link_pagamento")
	exigePermissaoParaPedir("financeiro.baixar&"+verPagarOuReceber, "excluir_extrato_bancario", "conciliar_linha_extrato", "dividir_linha_extrato",
		"ignorar_linha_extrato", "desfazer_linha_extrato", "excluir_regra_conciliacao", "ordenar_regras_conciliacao")
	exigePermissaoParaPedir("financeiro.baixar&"+verPagarOuReceber+"&financeiro.pagar.criar|financeiro.receber.criar", "criar_lancamento_linha_extrato")
	exigePermissaoParaPedir("integracoes.mercadopago.cobrar", "cancelar_link_pagamento")
	// MCP-61: boletos pelo agente (as permissões financeiro.boletos.criar, editar, exportar e importar entram em mcp:write: perms/escopos_boletos_aprovacao.go). Emitir o boleto
	// (registra a cobrança no banco), cancelar, protestar, conferir a emissão, gerar a remessa e aplicar ou descartar o retorno só passam pela fila de aprovação, mesmo com a classe
	// em «liberar» (a ferramenta recusa fora do canal da aprovação: soPelaAprovacao). Cada uma pede a permissão que o perms.Require do método do service confere; a chave sem ela
	// passa direto e a ferramenta devolve o 403, em vez de abrir um pedido que ninguém executaria. desfazer_lote_conciliacao (estorna baixas) também só passa pela fila, como desfazer_linha_extrato; salvar_regra_conciliacao e conciliar_lote_extrato seguem a regra da classe. As três ganham a
	// permissão do exigirExtrato do service (financeiro.baixar e ver o lado, SEG-51).
	e("financeiro", aprovacaomcp.RiscoAlto, "cancelar_boleto", "Cancelar boleto bancário (se já enviado, gera pedido de baixa na próxima remessa)")
	e("financeiro", aprovacaomcp.RiscoAlto, "protestar_boleto", "Pedir o protesto de boleto vencido (o cliente é negativado)")
	e("financeiro", aprovacaomcp.RiscoAlto, "conferir_emissao_boleto_banco_api", "Resolver boleto sem resposta do banco (liberar a conta ou vincular o código)")
	e("financeiro", aprovacaomcp.RiscoAlto, "gerar_remessa_boleto", "Gerar remessa de boletos para o banco (CNAB)")
	e("financeiro", aprovacaomcp.RiscoAlto, "aplicar_retorno_boleto", "Aplicar o retorno do banco (dá baixa nos recebimentos pagos)")
	e("financeiro", aprovacaomcp.RiscoAlto, "descartar_retorno_boleto", "Descartar a conferência de um retorno do banco")
	exigeAprovacao("cancelar_boleto", "protestar_boleto", "conferir_emissao_boleto_banco_api", "gerar_remessa_boleto", "aplicar_retorno_boleto", "descartar_retorno_boleto",
		"emitir_boleto_inter", "emitir_boleto_itau", "emitir_boleto_c6", "emitir_boleto_bb", "emitir_boleto_sicoob", "emitir_boleto_bradesco", "emitir_boleto_sicredi",
		"desfazer_lote_conciliacao")
	exigePermissaoParaPedir("financeiro.boletos.criar", "emitir_boleto_inter", "emitir_boleto_itau", "emitir_boleto_c6", "emitir_boleto_bb", "emitir_boleto_sicoob", "emitir_boleto_bradesco", "emitir_boleto_sicredi")
	exigePermissaoParaPedir("financeiro.boletos.editar", "cancelar_boleto", "protestar_boleto", "conferir_emissao_boleto_banco_api")
	exigePermissaoParaPedir("financeiro.boletos.exportar", "gerar_remessa_boleto")
	exigePermissaoParaPedir("financeiro.boletos.importar&financeiro.baixar", "aplicar_retorno_boleto") // o AplicarRetorno do service pede as duas
	exigePermissaoParaPedir("financeiro.boletos.importar", "descartar_retorno_boleto")
	exigePermissaoParaPedir("financeiro.baixar&"+verPagarOuReceber, "salvar_regra_conciliacao", "conciliar_lote_extrato", "desfazer_lote_conciliacao")
	// MCP-58: Canais de venda por operação. Conciliar o repasse (dá baixa em conta a receber) é risco alto e o lote que PAUSA anúncios (lote_anuncios_canais, risco por argumento)
	// só passam pela fila de aprovação, mesmo com a classe em «liberar» (a ferramenta recusa fora do canal da aprovação: soPelaAprovacao). Pausar um anúncio, mudar as regras,
	// importar anúncios e o relatório de liberações são risco médio; sincronizar a conta, marcar a conversa lida e salvar resposta rápida, baixo; excluir resposta rápida, médio.
	// As três configurações da conta e a entrega de dados da LGPD pedem canais.configurar, que nenhum escopo leva: ficam fora (operacaoAceita).
	e("sistema", aprovacaomcp.RiscoMedio, "pausar_anuncio_canal", "Pausar ou retomar a sincronização de um anúncio de canal de venda (interrompe o envio de estoque e preço)")
	e("sistema", aprovacaomcp.RiscoMedio, "salvar_regras_anuncio_canal", "Alterar as regras de um anúncio de canal de venda (enviar estoque e preço, preço fixo, quantidade fixa)")
	e("sistema", aprovacaomcp.RiscoMedio, "lote_anuncios_canais", "Reenviar estoque ou preço, pausar ou retomar vários anúncios de canal de venda")
	e("sistema", aprovacaomcp.RiscoMedio, "importar_anuncios_canais", "Importar os anúncios de uma conta de canal de venda")
	e("sistema", aprovacaomcp.RiscoBaixo, "sincronizar_conta_canal", "Sincronizar uma conta de canal de venda agora")
	e("sistema", aprovacaomcp.RiscoBaixo, "marcar_conversa_canal_lida", "Marcar como lidas as mensagens de uma conversa pós-venda de canal de venda")
	e("sistema", aprovacaomcp.RiscoBaixo, "salvar_resposta_rapida_canal", "Criar ou editar resposta rápida dos canais de venda")
	e("sistema", aprovacaomcp.RiscoMedio, "excluir_resposta_rapida_canal", "Excluir resposta rápida dos canais de venda")
	e("financeiro", aprovacaomcp.RiscoMedio, "importar_liberacoes_canais", "Importar o relatório de liberações do Mercado Pago (linhas novas no extrato da conciliação)")
	e("financeiro", aprovacaomcp.RiscoAlto, "conciliar_repasse_canal", "Conciliar o repasse de um pedido de canal com o extrato (baixa a conta a receber e leva a diferença para a tarifa)")
	exigeAprovacao("conciliar_repasse_canal")
	exigePermissaoParaPedir(canais.PermRepassesConciliar+"&financeiro.baixar&financeiro.receber.ver", "conciliar_repasse_canal") // as duas da rota (conciliar e financeiro.baixar) e o ver da conta a receber que a conciliação baixa
	// As que seguem a regra da classe também só abrem pedido para a chave que tem a permissão do service (quem aprova executa com a dele): a de editar anúncios, sincronizar,
	// responder (respostas rápidas) e, no relatório de liberações, conciliar o repasse, dar baixa e ver contas a pagar ou a receber (SEG-51). marcar_conversa_canal_lida
	// só pede canais.perguntas.ver, do escopo de leitura: nenhum grupo seria do mcp:write (o teste do QUAL-52 reprova), e ela fica sem a permissão do pedido.
	exigePermissaoParaPedir(canais.PermAnunciosEditar, "pausar_anuncio_canal", "salvar_regras_anuncio_canal", "lote_anuncios_canais", "importar_anuncios_canais")
	exigePermissaoParaPedir(canais.PermSincronizar, "sincronizar_conta_canal")
	exigePermissaoParaPedir(canais.PermPerguntasResponder, "salvar_resposta_rapida_canal", "excluir_resposta_rapida_canal")
	exigePermissaoParaPedir(canais.PermRepassesConciliar+"&financeiro.baixar&"+verPagarOuReceber, "importar_liberacoes_canais")
	// MCP-49: loja nova entra na empresa (numeração, preço, fiscal e acesso das pessoas): sempre espera uma pessoa, mesmo com a classe em «liberar»; o service confere config.lojas.
	exigeAprovacao("criar_loja")
	exigePermissaoParaPedir("config.lojas", "criar_loja")
	// MCP-50: as 13 que exigem aprovação e ainda não traziam a permissão, lida no perms.Require do método do service que cada ferramenta chama.
	// MCP-52: onde o service pede as três (transferências), a permissão do pedido usa «a&b&c» (todas de), lida por temPermissaoDoPedido.
	exigePermissaoParaPedir("itens.produtos.editar", "aplicar_reajuste_precos")
	// SEG-47: gerar código gasta um número da sequência da empresa; o service confere criar ou editar produto ou serviço.
	exigePermissaoParaPedir(itens.PermGerarCodigo(), "gerar_codigo_item")
	exigePermissaoParaPedir("fiscal.notas.cancelar", "cancelar_nfce_por_substituicao")
	exigePermissaoParaPedir("vendas.auxiliares.criar|vendas.auxiliares.editar", "salvar_situacao_pedido")
	exigePermissaoParaPedir("vendas.auxiliares.excluir", "excluir_situacao_pedido")
	exigePermissaoParaPedir("financeiro.pagar.criar|financeiro.pagar.editar", "salvar_conta_fixa")
	exigePermissaoParaPedir("financeiro.pagar.excluir", "excluir_conta_fixa")
	exigePermissaoParaPedir("financeiro.pagar.criar", "gerar_fatura_conta_fixa", "gerar_faturas_contas_fixas")
	exigePermissaoParaPedir("financeiro.pagar.criar&financeiro.receber.criar&financeiro.baixar", "transferir_entre_contas")
	exigePermissaoParaPedir("financeiro.pagar.excluir&financeiro.receber.excluir&financeiro.baixar", "excluir_transferencia_contas")
	exigePermissaoParaPedir("financeiro.auxiliares.criar|financeiro.auxiliares.editar", "salvar_conta_bancaria", "salvar_situacao_financeiro", "salvar_forma_financeiro")
	// atualizar_loja segue a regra da classe (não exige aprovação), mas o pedido que ela abre seria executado por quem aprova: a chave sem config.lojas não o abre.
	exigePermissaoParaPedir("config.lojas", "atualizar_loja")
	// SEG-52: baixa e emissão de nota. A aprovação executa com as permissões de quem aprova, então a chave sem o que o service confere não abre pedido.
	exigePermissaoParaPedir("financeiro.baixar&"+verPagarOuReceber, "baixar_lancamento")
	for _, n := range []string{"baixar_lancamento", "baixar_lancamentos_em_massa"} { // a em massa tem o mesmo «tipo» e a mesma conferência no service
		permissaoPorArgs[n] = permissaoPorTipo(permBaixarLado)
	}
	exigePermissaoParaPedir("fiscal.notas.emitir&fiscal.notas.ver", "emitir_nfe", "emitir_nfe_contingencia_svc") // a ferramenta lê a nota (ver) antes de emitir
	exigePermissaoParaPedir("fiscal.mdfe.emitir", "emitir_mdfe", "consultar_mdfe")                               // o service confere fiscal.mdfe.emitir (consultar também grava no manifesto)
	exigePermissaoParaPedir(permLoteNotas(true), "gerar_notas_em_lote")
	permissaoPorArgs["gerar_notas_em_lote"] = func(raw json.RawMessage) string {
		var in GerarNotasLoteIn
		// argumento ilegível: a mais exigente (a ferramenta recusa de qualquer jeito); sem «emitir», o lote emite, como no service
		return permLoteNotas(json.Unmarshal(raw, &in) != nil || in.Emitir == nil || *in.Emitir)
	}
	// SEG-53: nas escritas de lançamento com «tipo», a chave precisa do lado pedido, não de um lado qualquer.
	for nome, perm := range map[string]func(string) string{
		"atualizar_lancamento": permEditarLado, "cancelar_lancamento": permEditarLado, "excluir_lancamentos": permExcluirLado,
		"cancelar_confirmacao_lancamento": permBaixarLado, "enviar_documento_lancamento": permEnviarDocumentoLado,
	} {
		permissaoPorArgs[nome] = permissaoPorTipo(perm)
	}
	// SEG-53: as demais escritas de risco alto (e o link de pagamento), com o que o service de cada uma confere. As que leem a nota antes
	// pedem também o «ver». Ficam sem permissão do pedido, porque o service pede uma que o agente não tem: fechar_comissoes
	// (vendas.comissoes.fechar), definir_regras_venda_funcionario (cadastros.funcionarios.editar), desligar_webhook (config.webhooks) e
	// contador_fechar_periodo (sessão do portal do contador). As que seguem sem permissão estão em excecoesDaPermissaoDoPedido (QUAL-57), no teste.
	exigePermissaoParaPedir("fiscal.notas.cancelar&fiscal.notas.ver", "cancelar_nfe")
	exigePermissaoParaPedir("fiscal.notas.emitir&fiscal.notas.ver", "conciliar_nfe", "vincular_pagamento_nota", "cancelar_vinculo_pagamento_nota")
	exigePermissaoParaPedir("fiscal.nfse.emitir", "emitir_nfse")
	exigePermissaoParaPedir("fiscal.nfse.emitir&fiscal.nfse.criar", "substituir_nfse")
	exigePermissaoParaPedir(canais.PermPedidosFaturar+"&"+permLoteNotas(true), "faturar_pedido_canal")
	exigePermissaoParaPedir(permLoteNotas(false), "repetir_lote_notas") // «emitir» vem do lote gravado: sem ele, só o que vale para todo lote
	exigePermissaoParaPedir(notas.PermHomologacao(), "rodar_homologacao")
	exigePermissaoParaPedir("fiscal.auxiliares.editar", "salvar_simples_rtc", "salvar_numeracao_producao")
	exigePermissaoParaPedir("estoque.contagens.gerir", "fechar_contagem", "desfazer_contagem")
	exigePermissaoParaPedir("estoque.compras.editar", "estornar_recebimento_compra")
	exigePermissaoParaPedir("estoque.compras.excluir", "excluir_compras")
	exigePermissaoParaPedir("estoque.compras.importar|estoque.compras.criar|estoque.compras.editar", "servico_ativo_imobilizado")
	exigePermissaoParaPedir("estoque.custo.reavaliar", "reavaliar_custo_produto", "reavaliar_custos_lote")
	exigePermissaoParaPedir("financeiro.cheques.editar&financeiro.baixar", "devolver_cheque")
	exigePermissaoParaPedir("financeiro.pagar.editar", "pausar_conta_fixa", "reativar_conta_fixa")
	exigePermissaoParaPedir("financeiro.pagar.criar&financeiro.baixar", "registrar_adiantamento_fornecedor")
	exigePermissaoParaPedir("financeiro.receber.criar&financeiro.baixar", "registrar_adiantamento_cliente") // OE-29b
	exigePermissaoParaPedir("financeiro.pagar.criar&financeiro.baixar", "devolver_adiantamento_cliente")
	exigePermissaoParaPedir(financeiro.PermMPCobrar+"&financeiro.receber.ver", "criar_link_pagamento")
	// MP-02b: com pedido_id (a venda), o service pede também vendas.vendas.ver, como em CriarLinkMPDaVenda.
	permissaoPorArgs["criar_link_pagamento"] = func(raw json.RawMessage) string {
		var in CriarLinkPagamentoIn
		base := financeiro.PermMPCobrar + "&financeiro.receber.ver"
		if json.Unmarshal(raw, &in) != nil || in.PedidoID != "" { // argumento ilegível: a mais exigente (a ferramenta recusa de qualquer jeito)
			return base + "&vendas.vendas.ver"
		}
		return base
	}
	exigePermissaoParaPedir(cadastros.PermExcluirCampoExtra(), "excluir_campo_extra")
	exigePermissaoParaPedir("vendas.auxiliares.excluir", "excluir_forma_pagamento")
	exigePermissaoParaPedir("itens.auxiliares.excluir", "excluir_grupo_produtos", "excluir_tabela_preco")
}

// exigeAprovacao marca escritas que sempre esperam uma pessoa, mesmo com a classe em «liberar».
func exigeAprovacao(nomes ...string) {
	for _, n := range nomes {
		x := catalogoEscritas[n]
		x.ExigeAprovacao = true
		catalogoEscritas[n] = x
	}
}

// exigePermissaoParaPedir marca escritas cuja ferramenta recusa quem não tem a permissão: o porteiro deixa a chamada passar direto
// (a recusa vem da ferramenta) em vez de abrir um pedido que ninguém poderia executar. A permissão aceita «a|b» (uma de, como em
// perms.Require) e, só aqui, «a&b» (todas de): cada grupo separado por «&» tem a sintaxe de sempre, e a chave precisa passar em todos (MCP-52).
func exigePermissaoParaPedir(perm string, nomes ...string) {
	for _, n := range nomes {
		x := catalogoEscritas[n]
		x.PermissaoDoPedido = perm
		catalogoEscritas[n] = x
	}
}

// ctxDoPorteiro (SAAS-03): em ferramenta que só retira ou consulta, o serviço fora do plano não conta como falta de permissão; sem isto a
// chamada passaria direto, sem a aprovação que ela exige.
func ctxDoPorteiro(ctx context.Context, ferramenta string, args json.RawMessage) context.Context {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		m = nil // argumentos ilegíveis: vale só o nome da ferramenta
	}
	return perms.SemPlanoSe(ctx, perms.FerramentaSemPlano(ferramenta, m))
}

// semPermissaoDoPedido diz se a chave não tem a permissão que a escrita exige de quem pede (vazia = não exige nada).
func semPermissaoDoPedido(ctx context.Context, e aprovacaomcp.Escrita) bool {
	return e.PermissaoDoPedido != "" && !temPermissaoDoPedido(ctx, e.PermissaoDoPedido)
}

// gruposDoPedido separa a permissão do pedido nos grupos de «&» (todos precisam passar); cada grupo é lido como em perms.Require («a|b» = uma de).
// É a única leitura do «&»: temPermissaoDoPedido e os testes do catálogo (QUAL-52) usam esta.
func gruposDoPedido(expr string) []string { return strings.Split(expr, "&") }

// temPermissaoDoPedido lê a permissão de um pedido: «&» separa grupos (todos precisam passar) e cada grupo vale como em perms.Require
// («a|b» = uma de). Sem «&» é o perms.Require de sempre. Grupo vazio não passa em nenhuma chave (nega); o teste do catálogo reprova a
// declaração mal formada. perms.Require não muda: o «&» só existe no pedido do MCP.
func temPermissaoDoPedido(ctx context.Context, expr string) bool {
	for _, grupo := range gruposDoPedido(expr) {
		if grupo == "" || perms.Require(ctx, grupo) != nil { // grupo vazio nega até a chave com «*» (Can("") passaria)
			return false
		}
	}
	return true
}

// Ferramentas que gravam mas não passam pela aprovação: pedir a aprovação de uma compra ou de um pagamento (OE-19) já é um pedido.
var isentasDeAprovacao = map[string]bool{"solicitar_aprovacao": true}

// EscritaCatalogada devolve a entrada do catálogo de escritas (classe, risco, título) de uma ferramenta, e se ela é isenta
// da aprovação. O teste de paridade API x MCP (MCP-01) confere por aqui que toda ferramenta que grava está catalogada.
func EscritaCatalogada(nome string) (e aprovacaomcp.Escrita, catalogada, isenta bool) {
	e, catalogada = catalogoEscritas[nome]
	return e, catalogada, isentasDeAprovacao[nome]
}

func escritaDe(nome string) aprovacaomcp.Escrita {
	if e, ok := catalogoEscritas[nome]; ok {
		return e
	}
	return aprovacaomcp.Escrita{Nome: nome, Classe: "sistema", Risco: aprovacaomcp.RiscoMedio, Titulo: strings.ReplaceAll(nome, "_", " ")}
}

// escritaMCP guarda o que o servidor sabe de uma ferramenta que grava.
type escritaMCP struct {
	aprovacaomcp.Escrita
	validar func(raw json.RawMessage) error
	risco   func(raw json.RawMessage) string // risco que depende dos argumentos (MCP-30); vazio = o do catálogo
	// permissão do pedido que depende dos argumentos (SEG-52); sem a função vale a do catálogo
	permissao func(raw json.RawMessage) string
	entrada   *jsonschema.Schema // MCP-68: os campos que a ferramenta aceita
	// MCP-71: o que só o banco responde (existência, empresa, estado), conferido antes de nascer o pedido; nil = nada
	conferir func(ctx context.Context, raw json.RawMessage) error
	// o que o banco muda no pedido (título, aprovação obrigatória) conforme o registro; nil = nada
	ajustar func(ctx context.Context, raw json.RawMessage, x *aprovacaomcp.Escrita) error
}

// conferirAntesDoPedido liga a uma ferramenta já registrada a conferência no banco que roda antes do pedido de aprovação (MCP-71).
// A ferramenta aprovada não a repete: o service confere de novo ao executar.
func conferirAntesDoPedido[In any](b *builder, ferramenta string, f func(ctx context.Context, in In) error) {
	e, ok := b.escritas[ferramenta]
	if !ok {
		return // servidor sem aprovação: não há pedido
	}
	e.conferir = func(ctx context.Context, raw json.RawMessage) error {
		var in In
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		return f(ctx, in)
	}
	b.escritas[ferramenta] = e
}

// ajustarPedido liga a uma ferramenta já registrada o ajuste do pedido pelo que o registro é agora (o título que quem aprova lê e a
// aprovação obrigatória).
func ajustarPedido[In any](b *builder, ferramenta string, f func(ctx context.Context, in In, x *aprovacaomcp.Escrita) error) {
	e, ok := b.escritas[ferramenta]
	if !ok {
		return // servidor sem aprovação: não há pedido
	}
	e.ajustar = func(ctx context.Context, raw json.RawMessage, x *aprovacaomcp.Escrita) error {
		var in In
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		return f(ctx, in, x)
	}
	b.escritas[ferramenta] = e
}

// dosArgumentos devolve a escrita com a permissão do pedido, o risco (e a aprovação obrigatória) que dependem dos argumentos: «excluir» em massa de itens é de risco alto
// e sempre espera uma pessoa, mesmo com a classe em «liberar» (excluirSoPelaFila).
func (e escritaMCP) dosArgumentos(args json.RawMessage) aprovacaomcp.Escrita {
	x := e.Escrita
	if e.permissao != nil {
		x.PermissaoDoPedido = e.permissao(args)
	}
	if e.risco != nil {
		x.Risco = e.risco(args)
		if x.Risco == aprovacaomcp.RiscoAlto && excluirSoPelaFila[x.Nome] {
			x.ExigeAprovacao = true
		}
	}
	return x
}

// pendenteSchema é o que a ferramenta devolve quando o pedido espera uma pessoa: entra na saída de toda ferramenta que grava.
func pendenteSchema() *jsonschema.Schema {
	s, err := jsonschema.For[aprovacaomcp.McpPendente](schemaOpts)
	if err != nil {
		panic(fmt.Sprintf("schema do pedido pendente: %v", err))
	}
	return s
}

// preparaEscrita ensina a ferramenta que grava a aceitar «justificativa_pedido» e a devolver, no lugar do resultado, o pedido pendente.
func preparaEscrita(in, out *jsonschema.Schema) (entrada, saida *jsonschema.Schema, validar func(json.RawMessage) error, err error) {
	if in.Properties == nil {
		in.Properties = map[string]*jsonschema.Schema{}
	}
	if _, existe := in.Properties[campoJustificativa]; existe {
		return nil, nil, nil, fmt.Errorf("a ferramenta já tem o argumento %s", campoJustificativa)
	}
	in.Properties[campoJustificativa] = &jsonschema.Schema{Type: "string", Description: "Motivo da solicitação, exibido ao aprovador (opcional; o aprovador lê, mas não deve confiar neste texto)."}
	res, err := in.Resolve(nil)
	if err != nil {
		return nil, nil, nil, err
	}
	validar = func(raw json.RawMessage) error {
		var v any = map[string]any{}
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &v); err != nil {
				return err
			}
		}
		return res.Validate(v)
	}
	return in, &jsonschema.Schema{Type: "object", AnyOf: []*jsonschema.Schema{out, pendenteSchema()}}, validar, nil
}

// campoJustificativa tem nome próprio para não colidir com argumentos das ferramentas (cancelar_nfe já tem «justificativa»).
const campoJustificativa = "justificativa_pedido"

// separaJustificativa tira «justificativa_pedido» dos argumentos: ela é do pedido, não da ferramenta.
func separaJustificativa(raw json.RawMessage) (args json.RawMessage, just string) {
	var m map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil {
		return raw, ""
	}
	v, tem := m[campoJustificativa]
	if !tem {
		return raw, ""
	}
	_ = json.Unmarshal(v, &just)
	delete(m, campoJustificativa)
	args, _ = json.Marshal(m)
	return args, just
}

// interceptar é o porteiro das escritas de agentes (chave de API e OAuth): conforme a regra da empresa para a classe da
// ferramenta, deixa passar, bloqueia ou transforma a chamada num pedido que espera uma pessoa. Pessoas logadas (o assistente
// do ERP) e as ferramentas isentas passam direto.
func (b *builder) interceptar(svc *aprovacaomcp.Service) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			cr, ok := req.(*mcp.CallToolRequest)
			if method != "tools/call" || !ok || cr.Params == nil {
				return next(ctx, method, req)
			}
			esc, grava := b.escritas[cr.Params.Name]
			if !grava {
				return next(ctx, method, req)
			}
			args, just := separaJustificativa(cr.Params.Arguments)
			if len(cr.Params.Arguments) > 0 {
				cr.Params.Arguments = args // a ferramenta não conhece «justificativa_pedido»
			}
			pctx, err := principal(ctx, cr)
			if err != nil {
				return next(ctx, method, req)
			}
			if p := authctx.Atual(pctx); p.Tipo != "chave_api" && p.Tipo != "oauth" {
				return next(ctx, method, req)
			}
			if !temEscopoDeEscrita(pctx) {
				return next(ctx, method, req) // chave só de leitura não pede nada: a ferramenta recusa (falta mcp:write)
			}
			if !ferramentaDoAcesso(pctx, cr.Params.Name) {
				return next(ctx, method, req) // contador_* com chave: a ferramenta recusa, e quem aprovasse o pedido também não conseguiria executar
			}
			escrita := esc.dosArgumentos(args)
			if semPermissaoDoPedido(ctxDoPorteiro(pctx, cr.Params.Name, args), escrita) {
				return next(ctx, method, req) // a ferramenta recusa por falta de permissão: não nasce pedido
			}
			recusa := func(err error) (mcp.Result, error) {
				var r mcp.CallToolResult
				r.SetError(erro(pctx, err))
				return &r, nil
			}
			if b.ia != nil {
				if e := b.ia.ConferirEscritaIA(pctx, cr.Params.Name, args); e != nil {
					return recusa(e)
				}
			}
			if err := esc.validar(args); err != nil {
				// MCP-71: a que só roda aprovada responderia «exige aprovação humana» antes de olhar os argumentos; o motivo sai daqui.
				if _, ok := apperr.As(err); ok && escrita.ExigeAprovacao {
					return recusa(err)
				}
				return next(ctx, method, req) // argumentos inválidos: a ferramenta responde o erro de sempre, sem criar pedido
			}
			if b.guarda != nil {
				if err := b.guarda(pctx); err != nil {
					return next(ctx, method, req)
				}
			}
			if esc.conferir != nil {
				if err := esc.conferir(pctx, args); err != nil {
					return recusa(err)
				}
			}
			if esc.ajustar != nil {
				if err := esc.ajustar(pctx, args, &escrita); err != nil {
					return recusa(err)
				}
			}
			// PERM-19: ação que a empresa protege com confirmação reforçada (módulo em «ativo»): agente não confirma, então vira pedido
			// de aprovação humana. Em compat (todas as empresas hoje) acao é vazia e nada muda.
			acaoPerigosa, _, err := acesso.ConfirmacaoDoAgente(pctx, escrita.PermissaoDoPedido)
			if err != nil {
				return recusa(err)
			}
			d, err := svc.Interceptar(pctx, aprovacaomcp.Chamada{Escrita: escrita, Args: args, Justificativa: just, Confirmacao: string(acaoPerigosa)})
			if err != nil {
				return recusa(err)
			}
			switch d.Modo {
			case aprovacaomcp.ModoBloquear:
				var r mcp.CallToolResult
				r.SetError(errors.New(d.Mensagem))
				return &r, nil
			case aprovacaomcp.ModoPedir:
				raw, _ := json.Marshal(d.Pendente)
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}, StructuredContent: json.RawMessage(raw)}, nil
			}
			return next(ctx, method, req)
		}
	}
}

// temEscopoDeEscrita: a chave ou o acesso OAuth tem alguma permissão do escopo mcp:write (uma chave só de leitura não abre pedidos).
func temEscopoDeEscrita(ctx context.Context) bool {
	p := authctx.Atual(ctx)
	for _, perm := range perms.Escopos["mcp:write"] {
		if p.Can(perm) {
			return true
		}
	}
	return false
}

// Executar roda a ferramenta pelo mesmo caminho do assistente (os mesmos services), no contexto de quem aprovou.
func (b *builder) Executar(ctx context.Context, nome string, args json.RawMessage) (json.RawMessage, error) {
	for _, d := range b.defs {
		if d.Tool.Name != nome {
			continue
		}
		if d.ReadOnly {
			return nil, apperr.Conflict("Esta ferramenta não salva dados.")
		}
		if b.guarda != nil {
			if err := b.guarda(ctx); err != nil {
				return nil, err
			}
		}
		// d.Run não passa pelo esquema: o pedido que ficou pendente pode ter nascido antes de um limite novo (SEG-49).
		if esc, ok := b.escritas[nome]; ok {
			if err := esc.validar(args); err != nil {
				return nil, recusaNaAprovacao(err)
			}
		}
		r, err := d.Run(ctx, args)
		if err != nil {
			return nil, err
		}
		return json.Marshal(r)
	}
	return nil, apperr.Conflict("A ferramenta deste pedido não existe mais.")
}

// caminhoRecusado acha, na frase em inglês do validador de esquema, o caminho do campo recusado (o último é o mais fundo).
var caminhoRecusado = regexp.MustCompile(`validating (/properties/[^:]+):`)

// recusaNaAprovacao é o que quem aprova lê em «falhou»: em português e só com o nome do campo. O erro que já é do produto
// (validacaoExtra) passa como está.
func recusaNaAprovacao(err error) error {
	if _, ok := apperr.As(err); ok {
		return err
	}
	msg := "Os argumentos deste pedido não atendem aos limites atuais da ferramenta: nada foi salvo. Solicite ao agente um novo pedido, com valores dentro dos limites."
	if m := caminhoRecusado.FindAllStringSubmatch(err.Error(), -1); len(m) > 0 {
		campo := strings.NewReplacer("/properties/", ".", "/items", "").Replace(m[len(m)-1][1])
		msg += " Confira o campo «" + strings.TrimPrefix(campo, ".") + "»."
	}
	return apperr.InvalidMsg(msg)
}

// listaEscritas devolve as ferramentas que gravam e passam pela aprovação.
func (b *builder) listaEscritas() []aprovacaomcp.Escrita {
	out := make([]aprovacaomcp.Escrita, 0, len(b.escritas))
	for _, e := range b.escritas {
		out = append(out, e.Escrita)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Nome < out[j].Nome })
	return out
}

type ConsultarPedidoIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do pedido de aprovação que a ferramenta devolveu em pedido_id"`
}

type ListarPedidosAprovacaoIn struct {
	Estado string `json:"estado,omitempty" jsonschema:"pendente, historico, aprovada, falhou, rejeitada ou expirada (vazio: todos)"`
	Risco  string `json:"risco,omitempty" jsonschema:"baixo, medio ou alto (vazio: todos)"`
	Q      string `json:"q,omitempty" jsonschema:"texto a buscar no agente, na ferramenta ou no pedido"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

// addPedidosAprovacao: o agente consulta o que pediu (e a pessoa que o conectou vê os pedidos dele). Decidir só na tela.
func addPedidosAprovacao(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "consultar_pedido_aprovacao", Description: "Consulta um pedido de escrita que aguardava aprovação humana: estado (pendente, aprovada, rejeitada, expirada ou falhou), quem decidiu, o motivo da rejeição e o resultado da execução. Use o pedido_id que a ferramenta devolveu. Exibe apenas os pedidos feitos por você.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ConsultarPedidoIn) (aprovacaomcp.McpPedido, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return aprovacaomcp.McpPedido{}, err
			}
			return d.AprovacaoMCP.Obter(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_pedidos_aprovacao", Description: "Lista os pedidos de escrita que você fez e esperavam (ou esperam) aprovação humana, do mais novo para o mais antigo. estado=pendente mostra o que ainda espera uma pessoa.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarPedidosAprovacaoIn) (aprovacaomcp.McpPedidoPagina, error) {
			if in.Pagina <= 0 {
				in.Pagina = 1
			}
			return d.AprovacaoMCP.Listar(ctx, aprovacaomcp.McpPedidoFiltro{Estado: in.Estado, Risco: in.Risco, Q: in.Q, Page: in.Pagina, PerPage: 25})
		})
}
