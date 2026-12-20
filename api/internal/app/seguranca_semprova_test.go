package app_test

// semProvaIDs: operações autenticadas que a varredura TestPermVarreduraRotasSemPermissao chamou, com corpo e parâmetros válidos,
// e que NÃO responderam 403 a quem não tem nenhuma permissão (responderam 404, 409, 422...: o recurso, o estado ou uma regra de
// negócio vem antes da checagem, ou a rota é da própria pessoa). A varredura não prova a permissão nelas, então cada uma tem de ser
// conferida à mão (SEG-08, M2). A lista é um catraca: rota nova que não responde 403 reprova o teste até alguém conferir e
// acrescentar aqui; rota que passar a responder 403 pode ser tirada.
var semProvaIDs = []string{
	// CAD-01: a validação do corpo/parâmetros vem antes (422); a permissão cadastros.mesclar + editar do papel é provada em TestMesclaPermissoes
	"comparar-mesclagem-clientes", "comparar-mesclagem-fornecedores", "comparar-mesclagem-transportadoras",
	"anexar-pagina-concorrente",
	// CRM de campo: o esquema do Huma (mês e dia no padrão) reprova o corpo da varredura antes do service, que confere a permissão
	// (vendas.metas.editar, rotas.visitar|rotas.editar) logo no começo. A permissão é provada em crm_campo*_test.go.
	"adicionar-visita-roteiro",
	"copiar-metas-campo",
	"definir-metas-vendedor-campo",
	"atendente-whatsapp-definir",
	"atualizar-meta-venda",
	"atualizar-painel-layout",
	"atualizar-relatorio-agendado", // o corpo gerado pela varredura reprova no esquema do Huma (422) antes do service, que confere permAcesso como primeira linha
	"baixar-anexo",
	"canal-codigos-definir",
	"catalogo-painel",
	"celular-definir",
	"celular-estado",
	"celular-reenviar",
	"celular-remover",
	"celular-verificar",
	"conectar-integracao-chaves",
	"configurar-conexao-integracao", // a conexão é achada pelo id (404) antes de saber o provedor; a permissão é integracoes.configurar mais a do módulo de origem dele (conexaoGenerica), como testar e desconectar
	"confirmar-email-codigo",
	"confirmar-importacao",
	"confirmar-importacao-itens",
	"confirmar-importacao-lancamentos", // a importação é achada pelo id (404) antes de saber se é de contas a pagar ou a receber; só então o service confere a permissão do tipo (carregarImportacaoLanc)
	"confirmar-importacao-pedidos",     // a importação é achada pelo id (404) antes de saber se é de orçamentos ou de vendas; só então o service confere a permissão da etapa (carregarImportacaoPedidos)
	"confirmar-lote-migracao",
	"consultar-municipios",
	"consultar-ncm",
	"contar-notificacoes-nao-lidas",
	"confirmar-acao-perigosa", // PERM-19: só confere o desafio da própria pessoa (a varredura chama com um desafio inventado: 409); quem prova é sempre quem pediu (usuário + sessão)
	"copiar-metas-venda",
	"criar-meta-venda",
	"criar-painel-layout",
	"criar-pendencia-contabil-empresa", // o corpo gerado pela varredura reprova no esquema do Huma (422) antes do service, que confere a permissão como primeira linha
	"criar-relatorio-agendado",         // o corpo gerado pela varredura reprova no esquema do Huma (422) antes do service, que confere permAcesso como primeira linha
	"criar-rota-visita",
	"dados-painel",
	"definir-painel-layout-padrao",
	"desconectar-conexao-integracao",
	"duas-etapas-ativar",
	"duas-etapas-codigo-desligar",
	"duas-etapas-codigo-enviar",
	"duas-etapas-codigo-ligar",
	"duas-etapas-desligar",
	"duas-etapas-estado",
	"duas-etapas-iniciar",
	"duas-etapas-novos-codigos",
	"duas-etapas-prova-oauth",
	"duplicar-relatorio-personalizado",
	"enviar-agora-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"enviar-anexo",
	"enviar-certificado",
	"enviar-foto-produtos",
	"enviar-foto-servicos",
	"enviar-logo-loja",
	"enviar-lote-migracao",
	"estado-confirmacao-email",
	"excluir-anexo",
	"excluir-campo-extra",
	"excluir-painel-layout",
	"excluir-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"exportar-previa-personalizado",
	"exportar-relatorio",
	"exportar-relatorio-personalizado",
	"foto-clientes",
	"foto-fornecedores",
	"foto-funcionario",
	"foto-transportadoras",
	"gerar-pacote-contador",
	"gerar-previa-personalizado",
	"gerar-relatorio",
	"gerar-relatorio-personalizado",
	"historico-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"implantacao-painel",
	"importar-arquivo-cartoes", // a rota recebe multipart (o arquivo da adquirente) e a varredura manda JSON: o Huma recusa o formato (422) antes do service, que confere a permissão como primeira linha
	"importar-extrato-bancario",
	"importar-liberacoes-canais",
	"importar-notas-compras",
	"importar-retorno-boleto",
	"importar-xml-nfce",
	"importar-xml-nfe",
	"importar-xml-nfse",
	"inicial-painel",
	"iniciar-conexao-integracao",
	"iniciar-importacao-clientes",
	"iniciar-importacao-contas-a-pagar",   // o corpo gerado pela varredura reprova no esquema do Huma (422) antes do service, que confere a permissão como primeira linha
	"iniciar-importacao-contas-a-receber", // o corpo gerado pela varredura reprova no esquema do Huma (422) antes do service, que confere a permissão como primeira linha
	"iniciar-importacao-fornecedores",
	"iniciar-importacao-leads",             // o corpo gerado pela varredura reprova no esquema do Huma (422) antes do service, que confere prospeccao.editar como primeira linha
	"iniciar-importacao-pedidos-orcamento", // o corpo gerado pela varredura reprova no esquema do Huma (422) antes do service, que confere a permissão como primeira linha
	"iniciar-importacao-pedidos-venda",     // idem
	"iniciar-importacao-produtos",
	"iniciar-importacao-servicos",
	"ler-minhas-preferencias-ui",
	"ler-preferencias-notificacoes",
	"ler-xml-nfe",
	"listar-campos-extras",
	"listar-fontes-personalizados",
	"listar-grupos-compartilhar-personalizados",
	"listar-lojas",
	"listar-notificacoes",
	"listar-painel-layouts",
	"listar-permissoes",
	"listar-provedores-ia",
	"listar-relatorios",
	"listar-relatorios-personalizados",
	"listar/tipos-contato",
	"listar/tipos-endereco",
	"mapear-importacao",
	"mapear-importacao-itens",
	"mapear-importacao-lancamentos", // a importação é achada pelo id (404) antes de saber se é de contas a pagar ou a receber; só então o service confere a permissão do tipo (carregarImportacaoLanc)
	"mapear-importacao-pedidos",     // a importação é achada pelo id (404) antes de saber se é de orçamentos ou de vendas; só então o service confere a permissão da etapa (carregarImportacaoPedidos)
	"marcar-notificacao-lida",
	"marcar-notificacoes-lidas",
	"me",
	"mk-upload-imagem-campanha",
	"modelo-importacao-clientes",
	"modelo-importacao-fornecedores",
	"modelo-importacao-produtos",
	"modelo-importacao-servicos",
	"modelos-painel",
	"montar-pedido-de-modelo", // o modelo é achado pelo id (404) antes, porque a permissão é a de ver da etapa dele (orçamento ou venda)
	"oauth-conexoes",
	"oauth-consentimento",
	"oauth-revogar-conexao",
	"oauth-solicitacao",
	"obter-aprovacao-mcp",
	"obter-config-gerais",
	"obter-importacao",
	"obter-importacao-itens",
	"obter-importacao-lancamentos", // a importação é achada pelo id (404) antes de saber se é de contas a pagar ou a receber; só então o service confere a permissão do tipo (carregarImportacaoLanc)
	"obter-importacao-pedidos",     // a importação é achada pelo id (404) antes de saber se é de orçamentos ou de vendas; só então o service confere a permissão da etapa (carregarImportacaoPedidos)
	"obter-logo-loja",
	"obter-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"obter-relatorio-personalizado",
	"pausar-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"plataforma-auditoria",
	"plataforma-sino",              // WA-03: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-sino-lidos",        // WA-03: idem
	"plataforma-whatsapp-operacao", // WA-03: idem
	"agendar-mapa-carteira-campo",  // o esquema do Huma (data) reprova o corpo da varredura (422) antes do service, que confere rotas.visitar|rotas.editar na primeira linha (mapacarteira.go)
	"preparo-mdfe",                 // entrega_id é opcional no esquema: sem ele a varredura recebe 422 antes do service, que confere fiscal.mdfe.ver|fiscal.mdfe.emitir na primeira linha
	"plataforma-avisos",
	"plataforma-avisos-criar",
	"plataforma-avisos-encerrar",
	"plataforma-banco",
	"plataforma-custos",
	"plataforma-custos-salvar",
	"plataforma-empresa",
	"plataforma-empresa-acao",
	"plataforma-empresa-criar", // EMP-03: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-empresas",
	"plataforma-erros",
	"plataforma-eu",
	"plataforma-filas",             // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-filas-reprocessar", // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-fiscal",
	"plataforma-funil",
	"plataforma-ia-mensagens",
	"plataforma-integracoes",
	"plataforma-lgpd",            // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-lgpd-acessos",    // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-lgpd-andamento",  // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-lgpd-registrar",  // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-melhoria",        // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-melhoria-imagem", // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-melhoria-nova",   // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-melhorias",       // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-notas",
	"plataforma-notas-apagar",
	"plataforma-notas-criar",
	"plataforma-plano-salvar",    // EMP-04: console; 404 a quem não é dono
	"plataforma-planos",          // EMP-04: console; 404 a quem não é dono
	"plataforma-recursos",        // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-recursos-salvar", // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-resumo",          // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-resumo-enviar",   // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-resumo-salvar",   // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-seguranca",
	"plataforma-suporte",
	"plataforma-suporte-chamado",
	"plataforma-suporte-resolver",
	"plataforma-suporte-responder",
	"plataforma-teste-dias", // EMP-04: console; 404 a quem não é dono
	"plataforma-uso",
	"plataforma-vencimentos",
	"plataforma-visao-geral",
	"plataforma-vps",
	"previa-extrato-bancario",
	"previa-lote-migracao",
	"reabrir-periodo-empresa",
	"reenviar-confirmacao-email",
	"relatorio-roi",
	"remover-painel-layout-padrao",
	"repetir-lote-notas",
	"restaurar-minha-preferencia-ui",
	"restaurar-preferencias-notificacoes",
	"retomar-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"salvar-atendimento-ia",      // CH-IA: o corpo gerado fere o padrão HH:MM do horário (422 do esquema, antes do service); SalvarConfig confere config.canais na primeira linha e TestCHIAConfigHTTP prova o 403
	"salvar-config-boleto",
	"salvar-ia-resumo-config",
	"salvar-minha-preferencia-ui",
	"salvar-preferencias-notificacoes",
	"sugerir-integracao",
	"testar-conexao-integracao",
	"texto-whatsapp",
	"trocar-credenciais-integracao",
	"trocar-minha-senha",
	"whatsapp-plataforma-conectar",
	"whatsapp-plataforma-desconectar",
	"whatsapp-plataforma-estado",
}
