package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/google"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/acesso"
)

type StatusIntegracaoIn struct {
	Provedor string `json:"provedor" jsonschema:"identificador da integração: ml, magalu, amz, inter, mp, me, serasa, nuvem, shopify, tray, shopee, stone, mdfe, c6, itau, bb"`
}

type AtividadeIntegracaoIn struct {
	Provedor  string `json:"provedor" jsonschema:"identificador da integração: ml, magalu, amz, inter, mp, me, serasa, nuvem, shopify, tray, shopee, stone, mdfe, c6, itau, bb"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPagina int    `json:"por_pagina,omitempty" jsonschema:"itens por página (padrão 50, máximo 200)"`
}

type SugerirIntegracaoIn struct {
	Nome         string `json:"nome" jsonschema:"nome da integração desejada (2 a 80 caracteres)"`
	ParaQue      string `json:"para_que,omitempty" jsonschema:"para que a empresa usaria (até 600 caracteres)"`
	Importancia  string `json:"importancia,omitempty" jsonschema:"baixa, media ou alta"`
	EmailRetorno string `json:"email_retorno,omitempty" jsonschema:"e-mail para o time avisar quando houver novidade (opcional)"`
	Tipo         string `json:"tipo,omitempty" jsonschema:"sugestao (avisa os administradores do produto) ou interesse (apenas registra o «Avisar-me» de uma integração em breve)"`
}

// addIntegracoes registra a Central de integrações (INT-00) e, no MCP-07b, a atividade e as sugestões. Conectar, trocar
// credenciais, testar, desconectar e a lista de sugestões de todas as empresas ficam só na tela ou na API (exceções com motivo
// em mcpparidade/dominios_test.go): OAuth precisa do navegador, chaves nunca passam por agente e integracoes.configurar não
// entra no escopo mcp:write (a chave de API valeria também nas rotas HTTP de trocar e desconectar).
func addIntegracoes(b *builder, d Deps) {
	b.em(acesso.IACanais)
	def(b, &mcp.Tool{Name: "listar_integracoes", Description: "Lista as integrações da Central (Mercado Livre, Banco Inter, Mercado Pago, Melhor Envio, Serasa…) com o estado da empresa: conectada, com erro, disponível, em breve ou requer contrato; última sincronização e linha de atenção. Nunca mostra credenciais. Exige integracoes.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (integracoes.IntegCatalogo, error) {
			return d.Integracoes.Catalogo(ctx)
		})
	def(b, &mcp.Tool{Name: "status_integracao", Description: "Detalhe de uma integração: o que faz, o que precisa, as conexões da empresa com estado e erro, e a atividade recente. Nunca mostra credenciais. Exige integracoes.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in StatusIntegracaoIn) (integracoes.IntegDetalhe, error) {
			return d.Integracoes.Detalhe(ctx, in.Provedor)
		})
	if d.Google != nil {
		def(b, &mcp.Tool{Name: "status_integracao_google", Description: "Conexão do usuário conectado com o Google Agenda e Planilhas ou com o Outlook (calendário): qual provedor (google ou microsoft), se há conta conectada (e qual), se está ativa ou pede reconexão, o que o usuário escolheu sincronizar (a agenda do Nitrous no calendário «Nitrous» do provedor e o «Ocupado» importado de lá, apenas o horário), a última sincronização, o último erro e quantos eventos e blocos «Ocupado» há. Nenhum token é retornado. Somente leitura; sem parâmetros. Exige agenda.ver ou acesso aos relatórios.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(ctx context.Context, _ struct{}) (google.GoogleStatus, error) {
				return d.Google.Status(ctx)
			})
	}
	def(b, &mcp.Tool{Name: "atividade_integracao", Description: "Atividade de uma integração, da mais nova para a mais antiga: testes, sincronizações, avisos e falhas, com o resultado e um resumo de cada evento. Nunca mostra credenciais. Exige integracoes.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in AtividadeIntegracaoIn) (integracoes.IntegPaginaEventos, error) {
			return d.Integracoes.Atividade(ctx, in.Provedor, in.Pagina, in.PorPagina)
		})
	def(b, &mcp.Tool{Name: "registrar_sugestao_integracao", Description: "Registra a sugestão de uma integração que a empresa quer (ou o «Avisar-me» de uma integração em breve) e avisa, no sino, os administradores do produto. Até 10 por dia por usuário. Não conecta nada.", Annotations: escrita},
		func(ctx context.Context, in SugerirIntegracaoIn) (integracoes.IntegSugestaoOut, error) {
			return d.Integracoes.Sugerir(ctx, integracoes.IntegSugestaoIn{Nome: in.Nome, ParaQue: in.ParaQue, Importancia: in.Importancia, EmailRetorno: in.EmailRetorno, Tipo: in.Tipo})
		})
}
