package app_test

// semProvaIDs: operações autenticadas que a varredura TestPermVarreduraRotasSemPermissao chamou, com corpo e parâmetros válidos,
// e que NÃO responderam 403 a quem não tem nenhuma permissão. Cada uma tem um motivo na linha (SEG-08/09, TEST-01).
// A lista é uma catraca: rota nova que não responde 403 reprova o teste até alguém conferir e acrescentar aqui com o motivo;
// rota que passar a responder 403 tem de sair. As demais rotas autenticadas respondem 403 sem permissão e, em
// TestPermSemProvaRotas, NÃO respondem 403 a quem tem todas as permissões do catálogo (prova dos dois lados).
// As rotas de "livres" (própria sessão e catálogos) ficam só em TestPermVarreduraRotasSemPermissao.
var semProvaIDs = []string{
	// Área do dono da plataforma: 404 esconde a área de quem não é dono (não há permissão de empresa a conferir)
	"plataforma-atualizacoes",                  // 404: só o dono da plataforma
	"plataforma-atualizacoes-pedir",            // 404: só o dono da plataforma
	"plataforma-auditoria",                     // 404: só o dono da plataforma
	"plataforma-avisos",                        // 404: só o dono da plataforma
	"plataforma-avisos-criar",                  // 404: só o dono da plataforma
	"plataforma-avisos-encerrar",               // 404: só o dono da plataforma
	"plataforma-correio-anexo",                 // 404: só o dono da plataforma
	"plataforma-correio-arquivar",              // 404: só o dono da plataforma
	"plataforma-correio-bloquear",              // 404: só o dono da plataforma
	"plataforma-correio-bloqueios",             // 404: só o dono da plataforma
	"plataforma-correio-cancelar",              // 404: só o dono da plataforma
	"plataforma-correio-chamado",               // 404: só o dono da plataforma
	"plataforma-correio-chamado-previa",        // 404: só o dono da plataforma
	"plataforma-correio-configuracao",          // 404: só o dono da plataforma
	"plataforma-correio-conversa",              // 404: só o dono da plataforma
	"plataforma-correio-conversas",             // 404: só o dono da plataforma
	"plataforma-correio-desbloquear",           // 404: só o dono da plataforma
	"plataforma-correio-descartar",             // 404: só o dono da plataforma
	"plataforma-correio-endereco",              // 404: só o dono da plataforma
	"plataforma-correio-escrever",              // 404: só o dono da plataforma
	"plataforma-correio-excluir",               // 404: só o dono da plataforma
	"plataforma-correio-lida",                  // 404: só o dono da plataforma
	"plataforma-correio-modelo-criar",          // 404: só o dono da plataforma
	"plataforma-correio-modelo-excluir",        // 404: só o dono da plataforma
	"plataforma-correio-modelo-salvar",         // 404: só o dono da plataforma
	"plataforma-correio-modelos",               // 404: só o dono da plataforma
	"plataforma-correio-responder",             // 404: só o dono da plataforma
	"plataforma-cupom-aplicar",                 // 404: só o dono da plataforma
	"plataforma-cupom-criar",                   // 404: só o dono da plataforma
	"plataforma-cupom-editar",                  // 404: só o dono da plataforma
	"plataforma-cupom-encerrar",                // 404: só o dono da plataforma
	"plataforma-cupom-excluir",                 // 404: só o dono da plataforma
	"plataforma-cupom-pausar",                  // 404: só o dono da plataforma
	"plataforma-cupom-prorrogar",               // 404: só o dono da plataforma
	"plataforma-cupom-reativar",                // 404: só o dono da plataforma
	"plataforma-cupom-retirar-beneficio",       // 404: só o dono da plataforma
	"plataforma-cupom-usos",                    // 404: só o dono da plataforma
	"plataforma-cupons",                        // 404: só o dono da plataforma
	"plataforma-cupons-resumo",                 // 404: só o dono da plataforma
	"plataforma-issue-abrir",                   // 404: só o dono da plataforma
	"plataforma-ideia",                         // 404: só o dono da plataforma
	"plataforma-ideia-editar",                  // 404: só o dono da plataforma
	"plataforma-ideia-mover",                   // 404: só o dono da plataforma
	"plataforma-ideia-nova",                    // 404: só o dono da plataforma
	"plataforma-ideias",                        // 404: só o dono da plataforma
	"plataforma-issues",                        // 404: só o dono da plataforma
	"plataforma-issues-regras",                 // 404: só o dono da plataforma
	"plataforma-banco",                         // 404: só o dono da plataforma
	"plataforma-banco-pedir",                   // 404: só o dono da plataforma
	"plataforma-custos",                        // 404: só o dono da plataforma
	"plataforma-custos-salvar",                 // 404: só o dono da plataforma
	"plataforma-dominio",                       // 404: só o dono da plataforma
	"plataforma-empresa",                       // 404: só o dono da plataforma
	"plataforma-empresa-acao",                  // 404: só o dono da plataforma
	"plataforma-empresas",                      // 404: só o dono da plataforma
	"plataforma-erros",                         // 404: só o dono da plataforma
	"plataforma-erros-correcao",                // 404: só o dono da plataforma
	"plataforma-erros-por-dia",                 // 404: só o dono da plataforma
	"plataforma-ia-consumo",                    // 404: só o dono da plataforma
	"plataforma-ia-limite-empresa",             // 404: só o dono da plataforma
	"plataforma-ia-limites-gerais",             // 404: só o dono da plataforma
	"plataforma-erros-problema",                // 404: só o dono da plataforma
	"plataforma-erros-problemas",               // 404: só o dono da plataforma
	"plataforma-eu",                            // 404: só o dono da plataforma
	"plataforma-fiscal",                        // 404: só o dono da plataforma
	"plataforma-funil",                         // 404: só o dono da plataforma
	"plataforma-ia-mensagens",                  // 404: só o dono da plataforma
	"plataforma-integracoes",                   // 404: só o dono da plataforma
	"plataforma-liberacao-conceder",            // SAAS-02: console; 404 a quem não é dono
	"plataforma-liberacao-retirar",             // SAAS-02: console; 404 a quem não é dono
	"plataforma-liberacoes",                    // SAAS-02: console; 404 a quem não é dono
	"plataforma-liberacoes-observacoes",        // SAAS-02: console; 404 a quem não é dono
	"plataforma-lotes",                         // 404: só o dono da plataforma
	"plataforma-publicacoes",                   // 404: só o dono da plataforma
	"plataforma-notas",                         // 404: só o dono da plataforma
	"plataforma-notas-apagar",                  // 404: só o dono da plataforma
	"plataforma-notas-criar",                   // 404: só o dono da plataforma
	"plataforma-seguranca",                     // 404: só o dono da plataforma
	"plataforma-status",                        // 404: só o dono da plataforma
	"plataforma-status-incidente-apagar",       // 404: só o dono da plataforma
	"plataforma-status-incidente-atualizar",    // 404: só o dono da plataforma
	"plataforma-status-incidente-avisar",       // 404: só o dono da plataforma
	"plataforma-status-incidente-criar",        // 404: só o dono da plataforma
	"plataforma-status-publicar",               // 404: só o dono da plataforma
	"plataforma-suporte-acesso",                // 404: só o dono da plataforma
	"plataforma-suporte-entrar",                // 404: só o dono da plataforma
	"encerrar-acesso-suporte",                  // 404: só a própria sessão de suporte se encerra
	"plataforma-suporte",                       // 404: só o dono da plataforma
	"plataforma-suporte-chamado",               // 404: só o dono da plataforma
	"plataforma-suporte-resolver",              // 404: só o dono da plataforma
	"plataforma-suporte-responder",             // 404: só o dono da plataforma
	"plataforma-uso",                           // 404: só o dono da plataforma
	"plataforma-vencimentos",                   // 404: só o dono da plataforma
	"plataforma-registros",                     // 404: só o dono da plataforma
	"plataforma-registros-exportar",            // 404: só o dono da plataforma
	"plataforma-registros-operacao",            // 404: só o dono da plataforma
	"plataforma-registros-resumo",              // 404: só o dono da plataforma
	"plataforma-visao-geral",                   // 404: só o dono da plataforma
	"plataforma-vps",                           // 404: só o dono da plataforma
	"whatsapp-plataforma-conectar",             // 404: só o dono da plataforma
	"whatsapp-plataforma-desconectar",          // 404: só o dono da plataforma
	"whatsapp-plataforma-estado",               // 404: só o dono da plataforma
	"plataforma-liberacoes-bloqueio",           // SAAS-03: console; 404 a quem não é dono
	"plataforma-liberacoes-bloqueio-ativar",    // SAAS-03: console; 404 a quem não é dono
	"plataforma-liberacoes-bloqueio-desativar", // SAAS-03: console; 404 a quem não é dono
	"plataforma-alertas",                       // 404: só o dono da plataforma
	"plataforma-alertas-aparelho",              // 404: só o dono da plataforma
	"plataforma-alertas-aparelho-remover",      // 404: só o dono da plataforma
	"plataforma-alertas-salvar",                // 404: só o dono da plataforma
	"plataforma-alertas-teste",                 // 404: só o dono da plataforma
	"plataforma-clientes-saude",                // 404: só o dono da plataforma
	"plataforma-clientes-contatos",             // 404: só o dono da plataforma
	"plataforma-clientes-contato-registrar",    // 404: só o dono da plataforma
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
	// Recursos ocultados com 404 (por projeto, sem vazar existência) para quem não tem permissão/visibilidade; provados com recurso real em TestPermRotasComRecursoReal (TEST-01b)
	"exportar-relatorio-personalizado", // buscarRP devolve 404 se o usuário não tem permissão da fonte nem visibilidade (relatorios_personalizados_test.go)
	"gerar-relatorio-personalizado",    // buscarRP devolve 404 se o usuário não tem permissão da fonte nem visibilidade (relatorios_personalizados_test.go)
	"obter-aprovacao-mcp",              // quem não tem mcp.aprovacoes.ver|mcp.aprovar e não criou o pedido recebe 404 para não revelar pedidos alheios (mcp_aprovacao_test.go)
	"obter-relatorio-personalizado",    // buscarRP devolve 404 se o usuário não tem permissão da fonte nem visibilidade (relatorios_personalizados_test.go)
	// Rotas que a main ganhou depois do TEST-01 (motivo na linha); sai da lista a que a varredura nova provar
	// CAD-01: a validação do corpo/parâmetros vem antes (422); a permissão cadastros.mesclar + editar do papel é provada em TestMesclaPermissoes
	"comparar-mesclagem-clientes", "comparar-mesclagem-fornecedores", "comparar-mesclagem-transportadoras",
	// CRM de campo: o esquema do Huma (mês e dia no padrão) reprova o corpo da varredura antes do service, que confere a permissão
	// (vendas.metas.editar, rotas.visitar|rotas.editar) logo no começo. A permissão é provada em crm_campo*_test.go.
	"catalogo-painel",
	"celular-estado",
	"configurar-conexao-integracao",    // a conexão é achada pelo id (404) antes de saber o provedor; a permissão é integracoes.configurar mais a do módulo de origem dele (conexaoGenerica), como testar e desconectar
	"confirmar-importacao-lancamentos", // a importação é achada pelo id (404) antes de saber se é de contas a pagar ou a receber; só então o service confere a permissão do tipo (carregarImportacaoLanc)
	"confirmar-importacao-pedidos",     // a importação é achada pelo id (404) antes de saber se é de orçamentos ou de vendas; só então o service confere a permissão da etapa (carregarImportacaoPedidos)
	"consultar-cest",                   // tabela oficial pública embutida
	"consultar-cfop",                   // tabela oficial pública embutida
	"consultar-municipios",
	"consultar-ncm",
	"contar-notificacoes-nao-lidas",
	"confirmar-acao-perigosa", // PERM-19: só confere o desafio da própria pessoa (a varredura chama com um desafio inventado: 409); quem prova é sempre quem pediu (usuário + sessão)
	"criar-painel-layout",
	"dados-painel",
	"duas-etapas-codigo-enviar",
	"duas-etapas-estado",
	"duas-etapas-iniciar",
	"enviar-agora-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"enviar-lote-migracao",
	"estado-confirmacao-email",
	"excluir-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"exportar-previa-personalizado",
	"gerar-previa-personalizado",
	"historico-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"implantacao-painel",
	"importar-retorno-boleto",
	"inicial-painel",
	"ler-minhas-preferencias-ui",
	"ler-preferencias-notificacoes",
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
	"modelo-importacao-clientes",
	"modelo-importacao-fornecedores",
	"modelo-importacao-produtos",
	"modelo-importacao-servicos",
	"modelos-painel",
	"montar-pedido-de-modelo", // o modelo é achado pelo id (404) antes, porque a permissão é a de ver da etapa dele (orçamento ou venda)
	"oauth-conexoes",
	"obter-config-gerais",
	"obter-importacao-lancamentos",        // a importação é achada pelo id (404) antes de saber se é de contas a pagar ou a receber; só então o service confere a permissão do tipo (carregarImportacaoLanc)
	"obter-importacao-pedidos",            // a importação é achada pelo id (404) antes de saber se é de orçamentos ou de vendas; só então o service confere a permissão da etapa (carregarImportacaoPedidos)
	"obter-relatorio-agendado",            // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"pausar-relatorio-agendado",           // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"plataforma-sino",                     // WA-03: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-sino-lidos",               // WA-03: idem
	"plataforma-whatsapp-operacao",        // WA-03: idem
	"plataforma-whatsapp-numeros",         // CD-36: idem
	"plataforma-whatsapp-pausa",           // CD-36: idem
	"preparo-mdfe",                        // entrega_id é opcional no esquema: sem ele a varredura recebe 422 antes do service, que confere fiscal.mdfe.ver|fiscal.mdfe.emitir na primeira linha
	"plataforma-empresa-criar",            // EMP-03: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-filas",                    // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-filas-reprocessar",        // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-protecao",                 // console do dono (CD-45/46): 404 a quem não é dono (Service.Dono)
	"plataforma-protecao-bloquear",        // console do dono (CD-45/46): 404 a quem não é dono (Service.Dono)
	"plataforma-protecao-desbloquear",     // console do dono (CD-45/46): 404 a quem não é dono (Service.Dono)
	"plataforma-protecao-somente-leitura", // console do dono (CD-45/46): 404 a quem não é dono (Service.Dono)
	"plataforma-protecao-sessoes",         // console do dono (CD-45/46): 404 a quem não é dono (Service.Dono)
	"plataforma-protecao-previa",          // console do dono (CD-45/46): 404 a quem não é dono (Service.Dono)
	"plataforma-prazos",                   // console do dono (CD-45/46): 404 a quem não é dono (Service.Dono)
	"plataforma-prazo-criar",              // console do dono (CD-45/46): 404 a quem não é dono (Service.Dono)
	"plataforma-prazo-alterar",            // console do dono (CD-45/46): 404 a quem não é dono (Service.Dono)
	"plataforma-prazo-concluir",           // console do dono (CD-45/46): 404 a quem não é dono (Service.Dono)
	"plataforma-prazo-excluir",            // console do dono (CD-45/46): 404 a quem não é dono (Service.Dono)
	"plataforma-termos",                   // console do dono (CD-46): 404 a quem não é dono (Service.Dono)
	"plataforma-termos-publicar",          // console do dono (CD-46): 404 a quem não é dono (Service.Dono)
	"plataforma-termos-retirar",           // console do dono (CD-46): 404 a quem não é dono (Service.Dono)
	"termos-pendentes",                    // qualquer usuário logado lê os termos que ele mesmo precisa aceitar (CD-46)
	"termos-aceitar",                      // o aceite é do próprio usuário; o id é de uma versão da plataforma, sem dado de empresa (CD-46)
	"plataforma-lgpd",                     // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-lgpd-acessos",             // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-lgpd-andamento",           // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-lgpd-registrar",           // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-melhoria",                 // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-melhoria-imagem",          // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-melhoria-nova",            // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-melhorias",                // MEL-02: console; quem não é dono recebe 404 (Service.Dono)
	"plataforma-plano-salvar",             // EMP-04: console; 404 a quem não é dono
	"plataforma-planos",                   // EMP-04: console; 404 a quem não é dono
	"plataforma-recursos",                 // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-recursos-salvar",          // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-passkeys",                 // console-55: passkey do dono; quem não é dono recebe 404 (Service.Dono)
	"plataforma-passkeys-apagar",          // console-55: passkey do dono; quem não é dono recebe 404 (Service.Dono)
	"plataforma-passkeys-chave",           // console-55: passkey do dono; quem não é dono recebe 404 (Service.Dono)
	"plataforma-passkeys-concluir",        // console-55: passkey do dono; quem não é dono recebe 404 (Service.Dono)
	"plataforma-passkeys-iniciar",         // console-55: passkey do dono; quem não é dono recebe 404 (Service.Dono)
	"plataforma-github",                   // 404: só o dono da plataforma
	"plataforma-github-repetir",           // 404: só o dono da plataforma
	"plataforma-resumo",                   // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-resumo-enviar",            // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-resumo-salvar",            // console do dono da plataforma: quem não é dono recebe 404 de propósito (Service.Dono), como as demais rotas plataforma-*
	"plataforma-teste-dias",               // EMP-04: console; 404 a quem não é dono
	"plataforma-plano-duplicar",           // SAAS-01A: console; 404 a quem não é dono
	"plataforma-plano-arquivar",           // SAAS-01A: console; 404 a quem não é dono
	"plataforma-plano-reativar",           // SAAS-01A: console; 404 a quem não é dono
	"plataforma-plano-excluir",            // SAAS-01A: console; 404 a quem não é dono
	"plataforma-plano-realinhar",          // SAAS-01B: console; 404 a quem não é dono
	"plataforma-plano-previa",             // SAAS-01A: console; 404 a quem não é dono
	"plataforma-servicos",                 // SAAS-01A: console; 404 a quem não é dono
	"plataforma-servico-salvar",           // SAAS-01A: console; 404 a quem não é dono
	"plataforma-cadastro-planos",          // SAAS-04: console; 404 a quem não é dono
	"plataforma-cadastro-planos-salvar",   // SAAS-04: console; 404 a quem não é dono
	"plataforma-implantacao",              // CD-39/CD-40: console; 404 a quem não é dono
	"plataforma-interessados",             // CD-39/CD-40: console; 404 a quem não é dono
	"plataforma-interessado",              // CD-39/CD-40: console; 404 a quem não é dono
	"plataforma-interessado-criar",        // CD-39/CD-40: console; 404 a quem não é dono
	"plataforma-interessado-salvar",       // CD-39/CD-40: console; 404 a quem não é dono
	"plataforma-interessado-excluir",      // CD-39/CD-40: console; 404 a quem não é dono
	"plataforma-origens",                  // CD-39/CD-40: console; 404 a quem não é dono
	"plataforma-equipe",                   // CD-44: equipe do console; 404 a quem não é dono
	"plataforma-equipe-incluir",           // CD-44: equipe do console; 404 a quem não é dono
	"plataforma-equipe-papel",             // CD-44: equipe do console; 404 a quem não é dono
	"plataforma-equipe-remover",           // CD-44: equipe do console; 404 a quem não é dono
	"plataforma-cadastro-publico",         // CD-39/CD-40: console; 404 a quem não é dono
	"plataforma-cadastro-publico-salvar",  // CD-39/CD-40: console; 404 a quem não é dono
	"relatorio-roi",
	// Modelos de grupo: o modelo de grupo é catálogo do código; com chave inventada responde 404 antes de salvar o grupo, e salvarGrupoTx confere config.grupos (e que a pessoa só concede o que tem)
	"instanciar-modelo-grupo",
	// Aprovações: o substituto é lido para achar o titular; com id inventado é 404, e podeGerirSubstitutos confere a permissão sobre esse titular
	"remover-substituto-aprovacao",
	// Aprovações: a permissão depende da fonte do relatório (o recurso lido antes): id ou fonte inventados dão 404/422; com relatório real o service confere a permissão da fonte
	"pedir-exportacao-relatorio", "pedir-exportacao-personalizado", "pedir-exportacao-previa-personalizado",
	"restaurar-preferencias-notificacoes",
	"retomar-relatorio-agendado", // o agendamento é só de quem o criou (criado_por): para os outros é 404; criar, alterar, listar e opções exigem acesso a relatório (permAcesso)
	"salvar-atendimento-ia",      // CH-IA: o corpo gerado fere o padrão HH:MM do horário (422 do esquema, antes do service); SalvarConfig confere config.canais na primeira linha e TestCHIAConfigHTTP prova o 403
	"salvar-preferencias-notificacoes",
	"texto-whatsapp",
}
