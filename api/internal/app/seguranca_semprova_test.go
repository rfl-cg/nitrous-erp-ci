package app_test

// semProvaIDs: operações autenticadas que a varredura TestPermVarreduraRotasSemPermissao chamou, com corpo e parâmetros válidos,
// e que NÃO responderam 403 a quem não tem nenhuma permissão. Cada uma tem um motivo na linha (SEG-08/09, TEST-01).
// A lista é uma catraca: rota nova que não responde 403 reprova o teste até alguém conferir e acrescentar aqui com o motivo;
// rota que passar a responder 403 tem de sair. As demais rotas autenticadas respondem 403 sem permissão e, em
// TestPermSemProvaRotas, NÃO respondem 403 a quem tem todas as permissões do catálogo (prova dos dois lados).
// As rotas de "livres" (própria sessão e catálogos) ficam só em TestPermVarreduraRotasSemPermissao.
var semProvaIDs = []string{
	// Área do dono da plataforma: 404 esconde a área de quem não é dono (não há permissão de empresa a conferir)
	"plataforma-auditoria",            // 404: só o dono da plataforma
	"plataforma-avisos",               // 404: só o dono da plataforma
	"plataforma-avisos-criar",         // 404: só o dono da plataforma
	"plataforma-avisos-encerrar",      // 404: só o dono da plataforma
	"plataforma-banco",                // 404: só o dono da plataforma
	"plataforma-custos",               // 404: só o dono da plataforma
	"plataforma-custos-salvar",        // 404: só o dono da plataforma
	"plataforma-empresa",              // 404: só o dono da plataforma
	"plataforma-empresa-acao",         // 404: só o dono da plataforma
	"plataforma-empresas",             // 404: só o dono da plataforma
	"plataforma-erros",                // 404: só o dono da plataforma
	"plataforma-eu",                   // 404: só o dono da plataforma
	"plataforma-fiscal",               // 404: só o dono da plataforma
	"plataforma-funil",                // 404: só o dono da plataforma
	"plataforma-ia-mensagens",         // 404: só o dono da plataforma
	"plataforma-integracoes",          // 404: só o dono da plataforma
	"plataforma-notas",                // 404: só o dono da plataforma
	"plataforma-notas-apagar",         // 404: só o dono da plataforma
	"plataforma-notas-criar",          // 404: só o dono da plataforma
	"plataforma-seguranca",            // 404: só o dono da plataforma
	"plataforma-suporte",              // 404: só o dono da plataforma
	"plataforma-suporte-chamado",      // 404: só o dono da plataforma
	"plataforma-suporte-resolver",     // 404: só o dono da plataforma
	"plataforma-suporte-responder",    // 404: só o dono da plataforma
	"plataforma-uso",                  // 404: só o dono da plataforma
	"plataforma-vencimentos",          // 404: só o dono da plataforma
	"plataforma-visao-geral",          // 404: só o dono da plataforma
	"plataforma-vps",                  // 404: só o dono da plataforma
	"whatsapp-plataforma-conectar",    // 404: só o dono da plataforma
	"whatsapp-plataforma-desconectar", // 404: só o dono da plataforma
	"whatsapp-plataforma-estado",      // 404: só o dono da plataforma
	// Da própria conta (senha, celular, 2FA, e-mail, OAuth, preferências): não há permissão de grupo; a regra é ser a própria pessoa
	"atendente-whatsapp-definir",     // da própria conta
	"canal-codigos-definir",          // da própria conta
	"celular-definir",                // da própria conta
	"celular-reenviar",               // da própria conta
	"celular-remover",                // da própria conta
	"celular-verificar",              // da própria conta
	"confirmar-email-codigo",         // da própria conta
	"duas-etapas-ativar",             // da própria conta
	"duas-etapas-codigo-desligar",    // da própria conta
	"duas-etapas-codigo-ligar",       // da própria conta
	"duas-etapas-desligar",           // da própria conta
	"duas-etapas-novos-codigos",      // da própria conta
	"duas-etapas-prova-oauth",        // da própria conta
	"reenviar-confirmacao-email",     // da própria conta
	"trocar-minha-senha",             // da própria conta
	"oauth-consentimento",            // da própria conta
	"oauth-revogar-conexao",          // da própria conta
	"oauth-solicitacao",              // da própria conta
	"salvar-minha-preferencia-ui",    // da própria conta
	"restaurar-minha-preferencia-ui", // da própria conta
	// Dados da própria pessoa (layouts do painel, avisos, sugestão): o dono do recurso vem antes de qualquer permissão
	"atualizar-painel-layout",      // recurso da própria pessoa
	"definir-painel-layout-padrao", // recurso da própria pessoa
	"excluir-painel-layout",        // recurso da própria pessoa
	"remover-painel-layout-padrao", // recurso da própria pessoa
	"marcar-notificacao-lida",      // recurso da própria pessoa
	"sugerir-integracao",           // recurso da própria pessoa
	// PENDENTE (TEST-01b): a rota busca o recurso por id (404) antes de conferir a permissão; provar exige um recurso real criado por fixture
	"baixar-anexo",                     // 404 do recurso antes da permissão; falta fixture com recurso real
	"conciliar-linha-extrato",          // 404 do recurso antes da permissão; falta fixture com recurso real
	"conectar-integracao-chaves",       // 404 do recurso antes da permissão; falta fixture com recurso real
	"confirmar-importacao",             // 404 do recurso antes da permissão; falta fixture com recurso real
	"confirmar-importacao-itens",       // 404 do recurso antes da permissão; falta fixture com recurso real
	"confirmar-lote-migracao",          // 404 do recurso antes da permissão; falta fixture com recurso real
	"criar-lancamento-linha-extrato",   // 404 do recurso antes da permissão; falta fixture com recurso real
	"desconectar-conexao-integracao",   // 404 do recurso antes da permissão; falta fixture com recurso real
	"desfazer-linha-extrato",           // 404 do recurso antes da permissão; falta fixture com recurso real
	"dividir-linha-extrato",            // 404 do recurso antes da permissão; falta fixture com recurso real
	"duplicar-relatorio-personalizado", // 404 do recurso antes da permissão; falta fixture com recurso real
	"excluir-anexo",                    // 404 do recurso antes da permissão; falta fixture com recurso real
	"excluir-campo-extra",              // 404 do recurso antes da permissão; falta fixture com recurso real
	"exportar-relatorio",               // 404 do recurso antes da permissão; falta fixture com recurso real
	"exportar-relatorio-personalizado", // 404 do recurso antes da permissão; falta fixture com recurso real
	"gerar-relatorio",                  // 404 do recurso antes da permissão; falta fixture com recurso real
	"gerar-relatorio-personalizado",    // 404 do recurso antes da permissão; falta fixture com recurso real
	"ignorar-linha-extrato",            // 404 do recurso antes da permissão; falta fixture com recurso real
	"iniciar-conexao-integracao",       // 404 do recurso antes da permissão; falta fixture com recurso real
	"mapear-importacao",                // 404 do recurso antes da permissão; falta fixture com recurso real
	"mapear-importacao-itens",          // 404 do recurso antes da permissão; falta fixture com recurso real
	"obter-aprovacao-mcp",              // 404 do recurso antes da permissão; falta fixture com recurso real
	"obter-importacao",                 // 404 do recurso antes da permissão; falta fixture com recurso real
	"obter-importacao-itens",           // 404 do recurso antes da permissão; falta fixture com recurso real
	"obter-logo-loja",                  // 404 do recurso antes da permissão; falta fixture com recurso real
	"obter-relatorio-personalizado",    // 404 do recurso antes da permissão; falta fixture com recurso real
	"previa-lote-migracao",             // 404 do recurso antes da permissão; falta fixture com recurso real
	"repetir-lote-notas",               // 404 do recurso antes da permissão; falta fixture com recurso real
	"testar-conexao-integracao",        // 404 do recurso antes da permissão; falta fixture com recurso real
	"trocar-credenciais-integracao",    // 404 do recurso antes da permissão; falta fixture com recurso real
	// Rotas que a main ganhou depois do TEST-01 (motivo na linha); sai da lista a que a varredura nova provar
	// CAD-01: a validação do corpo/parâmetros vem antes (422); a permissão cadastros.mesclar + editar do papel é provada em TestMesclaPermissoes
	"comparar-mesclagem-clientes", "comparar-mesclagem-fornecedores", "comparar-mesclagem-transportadoras",
	"anexar-pagina-concorrente",
	// CRM de campo: o esquema do Huma (mês e dia no padrão) reprova o corpo da varredura antes do service, que confere a permissão
	// (vendas.metas.editar, rotas.visitar|rotas.editar) logo no começo. A permissão é provada em crm_campo*_test.go.
	"adicionar-visita-roteiro",
	"copiar-metas-campo",
	"definir-metas-vendedor-campo",
	"atualizar-meta-venda",
	"atualizar-relatorio-agendado", // o corpo gerado pela varredura reprova no esquema do Huma (422) antes do service, que confere permAcesso como primeira linha
	"catalogo-painel",
	"celular-estado",
	"configurar-conexao-integracao",    // a conexão é achada pelo id (404) antes de saber o provedor; a permissão é integracoes.configurar mais a do módulo de origem dele (conexaoGenerica), como testar e desconectar
	"confirmar-importacao-lancamentos", // a importação é achada pelo id (404) antes de saber se é de contas a pagar ou a receber; só então o service confere a permissão do tipo (carregarImportacaoLanc)
	"confirmar-importacao-pedidos",     // a importação é achada pelo id (404) antes de saber se é de orçamentos ou de vendas; só então o service confere a permissão da etapa (carregarImportacaoPedidos)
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
	"duas-etapas-codigo-enviar",
	"duas-etapas-estado",
	"duas-etapas-iniciar",
	"enviar-agora-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"enviar-anexo",
	"enviar-certificado",
	"enviar-foto-produtos",
	"enviar-foto-servicos",
	"enviar-logo-loja",
	"enviar-lote-migracao",
	"estado-confirmacao-email",
	"excluir-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"exportar-previa-personalizado",
	"foto-clientes",
	"foto-fornecedores",
	"foto-funcionario",
	"foto-transportadoras",
	"gerar-pacote-contador",
	"gerar-previa-personalizado",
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
	"mapear-importacao-lancamentos", // a importação é achada pelo id (404) antes de saber se é de contas a pagar ou a receber; só então o service confere a permissão do tipo (carregarImportacaoLanc)
	"mapear-importacao-pedidos",     // a importação é achada pelo id (404) antes de saber se é de orçamentos ou de vendas; só então o service confere a permissão da etapa (carregarImportacaoPedidos)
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
	"obter-config-gerais",
	"obter-importacao-lancamentos", // a importação é achada pelo id (404) antes de saber se é de contas a pagar ou a receber; só então o service confere a permissão do tipo (carregarImportacaoLanc)
	"obter-importacao-pedidos",     // a importação é achada pelo id (404) antes de saber se é de orçamentos ou de vendas; só então o service confere a permissão da etapa (carregarImportacaoPedidos)
	"obter-relatorio-agendado",     // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"pausar-relatorio-agendado",    // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"plataforma-sino",              // WA-03: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-sino-lidos",        // WA-03: idem
	"plataforma-whatsapp-operacao", // WA-03: idem
	"agendar-mapa-carteira-campo",  // o esquema do Huma (data) reprova o corpo da varredura (422) antes do service, que confere rotas.visitar|rotas.editar na primeira linha (mapacarteira.go)
	"preparo-mdfe",                 // entrega_id é opcional no esquema: sem ele a varredura recebe 422 antes do service, que confere fiscal.mdfe.ver|fiscal.mdfe.emitir na primeira linha
	"plataforma-empresa-criar",     // EMP-03: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-filas",             // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-filas-reprocessar", // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-lgpd",              // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-lgpd-acessos",      // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-lgpd-andamento",    // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-lgpd-registrar",    // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-melhoria",          // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-melhoria-imagem",   // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-melhoria-nova",     // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-melhorias",         // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-plano-salvar",      // EMP-04: console; 404 a quem não é dono
	"plataforma-planos",            // EMP-04: console; 404 a quem não é dono
	"plataforma-recursos",          // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-recursos-salvar",   // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-resumo",            // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-resumo-enviar",     // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-resumo-salvar",     // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-teste-dias",        // EMP-04: console; 404 a quem não é dono
	"previa-extrato-bancario",
	"reabrir-periodo-empresa",
	"relatorio-roi",
	"restaurar-preferencias-notificacoes",
	"retomar-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"salvar-atendimento-ia",      // CH-IA: o corpo gerado fere o padrão HH:MM do horário (422 do esquema, antes do service); SalvarConfig confere config.canais na primeira linha e TestCHIAConfigHTTP prova o 403
	"salvar-config-boleto",
	"salvar-ia-resumo-config",
	"salvar-preferencias-notificacoes",
	"texto-whatsapp",
}
