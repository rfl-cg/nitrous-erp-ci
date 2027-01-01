// UX-37/UX-38: rótulos em português das ações do histórico (`audit.List`) das fichas. Um mapa por tela, no mesmo arquivo,
// para o guarda `scripts/check-rotulos-auditoria.mjs` conferir cada ação que o Go grava contra o que a tela sabe mostrar.
// Lançamento, pedido (`vendas/Ver.tsx`) e cadastro (`cadastros/PessoaFicha.tsx`) têm o tom próprio de cada tela e dividem o que é igual (anexos).

/** O que a tela mostra quando a ação ainda não tem rótulo: nunca o código técnico (ele vai no `title`, para o suporte). */
export const ROTULO_ACAO_DESCONHECIDA = "Atualização do sistema";

/** Política, grupos, redes e sessões de acesso. */
export const ROTULOS_ACESSO: Record<string, string> = {
  // CD-17: acesso de suporte (entidade «suporte»)
  entrou: "O suporte do Nitrous acessou a conta (somente leitura)",
  saiu: "O acesso de suporte terminou",
  permitido: "Acesso de suporte permitido pela empresa",
  bloqueado: "Acesso de suporte bloqueado pela empresa",
  modelo_instanciado: "Grupo criado a partir de um modelo",
  modelo_atualizado: "Grupo atualizado a partir de um modelo",
  grupos_importados: "Grupos importados",
  versao_publicada: "Versão da política publicada",
  modo_alterado: "Modo do controle de acesso alterado (compatível, sombra ou ativo)",
  piloto_divergencia_explicada: "Diferença do piloto de permissões marcada como esperada",
  piloto_correcao_registrada: "Correção do piloto de permissões registrada",
  revisao_solicitada: "Revisão da política solicitada",
  quatro_maos_alterado: "Regra de publicação a quatro mãos alterada",
  simulacao: "Simulação de acesso realizada",
  tipo_negadas_alterados: "Tipo ou negações do grupo alterados",
  duas_etapas_dispensada: "Verificação em duas etapas dispensada",
  duas_etapas_exigida: "Verificação em duas etapas exigida",
  contexto_alterado: "Regras de horário, rede ou canal alteradas",
  criada: "Rede cadastrada",
  excluida: "Rede excluída",
  sessao_encerrada: "Sessão encerrada",
  sessoes_encerradas: "Sessões encerradas",
  aparelho_bloqueado: "Aparelho bloqueado",
  aparelho_desbloqueado: "Aparelho desbloqueado",
  aparelho_confiado: "Aparelho marcado como confiável",
  aparelho_desconfiado: "Confiança no aparelho removida",
  entrada_recusada_aparelho_bloqueado: "Entrada recusada por bloqueio do aparelho",
  entrada_recusada_limite_de_sessoes: "Entrada recusada pelo limite de sessões",
  delegacao_criada: "Delegação de acesso criada",
  delegacao_revogada: "Delegação de acesso revogada",
};

/** Nome das entidades de acesso, onde a tela mostraria a chave (trilha de acesso; «Logs do sistema» vem do servidor, que copia daqui). */
export const ROTULOS_ENTIDADE_ACESSO: Record<string, string> = {
  politica: "Política de acesso",
  grupo_acesso: "Grupo de acesso",
  rede_conhecida: "Rede conhecida",
  sessao: "Sessão",
  usuario_acesso: "Acesso de uma pessoa",
  politica_campos: "Campos sensíveis",
  sessoes_politicas: "Regras de sessão",
  limites: "Limites",
  escopos_registro: "Escopo de registros",
  acoes_confirmacao: "Ações com confirmação",
};

/** Áreas da trilha de acesso (`Dominio` do registro): as entidades de acesso e as que só a trilha tem. */
export const ROTULOS_DOMINIO_TRILHA: Record<string, string> = {
  ...ROTULOS_ENTIDADE_ACESSO,
  aprovacao: "Aprovação",
  "seguranca.emergencia": "Acesso de emergência",
  "seguranca.trilha": "Trilha de acesso",
};

/** Anexos do cadastro e do lançamento (`cadastros/anexos.go`): a mesma frase nas duas telas. */
export const ROTULOS_ANEXO: Record<string, string> = {
  anexo_adicionado: "Anexo adicionado",
  anexo_removido: "Anexo removido",
};

/** Ações que o Go grava para o lançamento (`audit.Log(ctx, tx, "lancamento", …)`). Ação nova no Go sem linha aqui reprova no guarda. */
export const ROTULOS_LANCAMENTO: Record<string, string> = {
  criado: "Lançamento criado",
  atualizado: "Dados alterados",
  baixa: "Baixa registrada",
  baixa_estornada: "Confirmação cancelada (baixa estornada)",
  cancelado: "Lançamento cancelado",
  excluido: "Lançamento excluído",
  pix_gerado: "Pix gerado",
  pix_enviado: "Pix enviado por e-mail",
  boleto_enviado: "Boleto enviado ao cliente",
  boleto_destino_alterado: "Destinatário do boleto diferente do cadastro",
  ...ROTULOS_ANEXO,
  boleto_gerado: "Boleto gerado",
  conciliado: "Conciliado com o extrato",
  conciliacao_desfeita: "Conciliação desfeita",
  envio_enviado: "Documento enviado por e-mail",
  envio_falhou: "Falha ao enviar o documento por e-mail",
  mp_link_gerado: "Link de pagamento gerado",
  mp_link_cancelado: "Link de pagamento cancelado",
  cobranca_com_boleto_aberto: "Cobrança confirmada com boleto ou Pix em aberto",
  cobranca_com_link_ativo: "Cobrança confirmada com link de pagamento ativo",
  mp_point_enviada: "Cobrança enviada à maquininha",
  mp_point_paga: "Paga na maquininha",
  mp_point_cancelada: "Cobrança na maquininha cancelada",
  mp_point_estornada: "Pagamento na maquininha devolvido",
  mp_pago: "Pago pelo link de pagamento",
  mp_pagamento_resolvido: "Pagamento por link marcado como já resolvido",
  nfse_rascunho: "Rascunho de nota de serviço criado",
  orcamento_excecao: "Exceção de orçamento autorizada",
  aprovacao_solicitada: "Aprovação solicitada",
  aprovacao_aprovada: "Pagamento aprovado",
  aprovacao_rejeitada: "Pagamento rejeitado",
  aprovacao_cancelada: "Aprovação cancelada",
  aprovacao_nivel_aprovado: "Nível da aprovação aprovado; segue para o próximo",
  aprovacao_voto_registrado: "Voto de aprovação registrado; faltam outras pessoas no nível",
  pix_api_gerado: "Pix gerado pelo banco",
  pix_api_pago: "Pago pelo Pix (banco)",
  limite_consumo: "Teto acumulado de pagamentos atualizado",
  teto_liberado_gerente: "Teto de pagamentos liberado pelo gerente",
  teto_liberado_aprovacao: "Teto liberado pela aprovação remota",
  anotado: "Comentário registrado",
  contato_registrado: "Contato de cobrança registrado",
};

/**
 * Ações que o Go grava para o pedido (`audit.Log(ctx, tx, "pedido", …)` e `aprovacao_<acao>` da venda). A tela escreve «O documento » antes,
 * então cada frase continua o sujeito («foi assinado pelo cliente»). Os textos que já existiam não mudam.
 */
export const ROTULOS_PEDIDO: Record<string, string> = {
  link_gerado: "teve um link público novo gerado",
  link_cancelado: "teve o link público cancelado",
  criado: "foi cadastrado no sistema",
  atualizado: "foi alterado",
  situacao_alterada: "teve a situação alterada",
  link_rastreio: "teve o rastreio de aberturas do link ativado ou desativado",
  venda_gerada: "foi convertido em venda",
  venda_da_troca: "foi aberta a partir de uma troca (com o vale da devolução)",
  venda_excluida: "teve a venda excluída (voltou a ser orçamento)",
  excluido: "foi excluído",
  agrupado: "foi agrupado em outro documento",
  limite_liberado: "teve o limite de crédito do cliente liberado pelo gerente",
  liberacao_gerente: "teve uma liberação do gerente",
  prazo_liberado: "teve a venda a prazo liberada pelo gerente",
  limite_consumo: "consumiu parte do teto acumulado do vendedor",
  credito_preautorizado_usado: "usou crédito de desconto pré-autorizado",
  credito_preautorizado_devolvido: "teve o crédito de desconto pré-autorizado devolvido ao saldo",
  aprovacao_solicitada: "teve a aprovação solicitada",
  aprovacao_aprovada: "teve a aprovação aprovada",
  aprovacao_rejeitada: "teve a aprovação rejeitada",
  aprovacao_cancelada: "teve o pedido de aprovação cancelado",
  aprovacao_nivel_aprovado: "teve um nível da aprovação aprovado (segue para o próximo)",
  aprovacao_voto_registrado: "teve um voto de aprovação registrado (faltam outras pessoas no nível)",
  assinado: "foi assinado pelo cliente",
  devolucao_registrada: "teve uma devolução registrada",
  nota_servico_falhou: "teve a nota de serviço recusada",
  opcionais_escolhidos: "teve os opcionais selecionados",
  opcionais_descartados: "teve os opcionais descartados",
  motivo_perda: "foi dado como perdido",
  anotada: "recebeu um comentário",
  revisao_criada: "teve uma revisão criada",
  enviado_por_email: "foi enviado ao cliente por e-mail",
  enviado_por_whatsapp: "foi enviado ao cliente por WhatsApp",
  link_enviado_whatsapp: "teve o link preparado para envio por WhatsApp",
  envio_falhou: "teve uma falha no envio ao cliente",
};

/** O que o pedido mostra, depois de «O documento », quando a ação ainda não tem rótulo. */
export const ROTULO_PEDIDO_DESCONHECIDO = "teve uma atualização do sistema";

/** Ações que o Go grava para o cliente e o fornecedor (`cadastros/pessoas.go`, `vendas/restricao_cliente.go`). Título curto, sem sujeito. */
export const ROTULOS_CLIENTE: Record<string, string> = {
  criado: "Cadastro criado",
  atualizado: "Dados alterados",
  excluido: "Cadastro excluído",
  excluir: "Cadastro excluído", // a ação em massa grava o verbo (pessoas.go, in.Acao)
  ativar: "Ativado",
  inativar: "Inativado",
  trocar_vendedor: "Vendedor alterado",
  foto_alterada: "Foto alterada",
  mesclado: "Cadastro mesclado (absorveu outro cadastro)",
  mesclado_em: "Cadastro mesclado em outro",
  relatorio_titular: "Relatório de dados entregue ao titular (LGPD)",
  anonimizado: "Cadastro anonimizado (LGPD)",
  extrato_enviado: "Extrato enviado por e-mail",
  extrato_falhou: "Falha ao enviar o extrato por e-mail",
  anonimizacao_recusada: "Anonimização recusada (nota ou conta em aberto); marketing bloqueado",
  ...ROTULOS_ANEXO,
  situacao_venda_alterada: "Situação de venda alterada",
  // `venda_liberada_gerente` é o que a venda de cliente bloqueado grava (vendas/restricao_cliente.go); `venda_liberada`, o que a ficha grava ao liberar (cadastros/pessoas.go).
  venda_liberada_gerente: "Venda liberada pelo gerente",
  venda_liberada: "Venda liberada pelo gerente",
  // a importação de canal não é barrada pelo bloqueio (PENDENCIAS M1): a venda entra e o histórico avisa.
  venda_importada_cliente_bloqueado: "Venda importada de canal com o cliente bloqueado",
};

/**
 * Texto da ação e o código técnico (`title`) quando a ação é desconhecida. `prefixos` aceita famílias abertas (`envio_` + situação)
 * e `desconhecido` troca o texto padrão quando a tela precisa de uma frase que continue o sujeito.
 */
export function rotuloAcao(
  mapa: Record<string, string>,
  acao: string,
  opcoes: { prefixos?: Record<string, string>; desconhecido?: string } = {},
): { texto: string; codigo?: string } {
  const exato = mapa[acao];
  if (exato) return { texto: exato };
  const familia = Object.entries(opcoes.prefixos ?? {}).find(([prefixo]) => acao.startsWith(prefixo));
  if (familia) return { texto: familia[1], codigo: acao };
  return { texto: opcoes.desconhecido ?? ROTULO_ACAO_DESCONHECIDA, codigo: acao };
}

/** Ação do lançamento. O prefixo `envio_` vale para qualquer situação do envio. */
export const rotuloAcaoLancamento = (acao: string) => rotuloAcao(ROTULOS_LANCAMENTO, acao, { prefixos: { envio_: "Envio de documento" } });
export const rotuloAcaoPedido = (acao: string) => rotuloAcao(ROTULOS_PEDIDO, acao, { desconhecido: ROTULO_PEDIDO_DESCONHECIDO });
export const rotuloAcaoCliente = (acao: string) => rotuloAcao(ROTULOS_CLIENTE, acao);

/** Histórico da NFS-e (`nota_servico`) e das escolhas da loja (`nfse_loja`), na ficha da nota. */
export const ROTULOS_NOTA_SERVICO: Record<string, string> = {
  criada: "A NFS-e foi criada em rascunho",
  atualizada: "Rascunho atualizado",
  editada: "Rascunho atualizado",
  duplicada: "Criada por duplicação",
  excluida: "Rascunho excluído",
  importada: "NFS-e importada do XML",
  emissao_iniciada: "Envio à Sefin iniciado",
  enviando: "Enviada: resposta ainda não recebida",
  envio_incerto: "A resposta do envio não foi confirmada",
  envio_nao_iniciado: "Nada foi enviado à Sefin: falha antes do envio",
  aprovada: "NFS-e aprovada pela Sefin",
  reprovada: "NFS-e reprovada pela Sefin",
  cancelada: "NFS-e cancelada",
  consultada: "Situação consultada na Sefin",
  consulta_falhou: "Não foi possível consultar a Sefin",
  consulta_erro: "A Sefin devolveu um erro na consulta",
  consulta_nao_recebida: "A Sefin não recebeu a DPS",
  enviada_por_email: "NFS-e enviada por e-mail",
  link_gerado: "Link público novo gerado",
  link_cancelado: "Link público cancelado",
  link_enviado_whatsapp: "Link preparado para envio por WhatsApp",
  substituicao_iniciada: "Substituição iniciada: nota substituta criada",
  substituida: "NFS-e substituída e cancelada",
  configuracao_salva: "Configuração da NFS-e salva",
  substituicao_ligada: "Substituição de NFS-e ativada",
  substituicao_desligada: "Substituição de NFS-e desativada",
  obra_ligada: "Dados de obra (construção civil) ativados",
  obra_desligada: "Dados de obra (construção civil) desativados",
  ibscbs_homologacao_ligada: "IBS/CBS da NFS-e em homologação ativado",
  ibscbs_homologacao_desligada: "IBS/CBS da NFS-e em homologação desativado",
  ibscbs_producao_ligada: "IBS/CBS da NFS-e em produção ativado",
  ibscbs_producao_desligada: "IBS/CBS da NFS-e em produção desativado",
  leiaute102_homologacao_ligada: "Leiaute 1.02 da NFS-e em homologação ativado",
  leiaute102_homologacao_desligada: "Leiaute 1.02 da NFS-e em homologação desativado",
  leiaute102_producao_ligada: "Leiaute 1.02 da NFS-e em produção ativado",
  leiaute102_producao_desligada: "Leiaute 1.02 da NFS-e em produção desativado",
};

export const rotuloAcaoNotaServico = (acao: string) => rotuloAcao(ROTULOS_NOTA_SERVICO, acao);

/** Mudanças de acesso e de segurança, inclusive os eventos da emergência. */
export const ROTULOS_SEGURANCA: Record<string, string> = {
  iniciada: "Emergência iniciada",
  encerrada: "Emergência encerrada pela pessoa",
  revisada: "Emergência revisada",
  alterada: "Configuração alterada",
  grupos_alterados: "Grupos de acesso alterados",
  ajustes_alterados: "Permissões individuais alteradas",
};

export const ROTULOS_IA: Record<string, string> = {
  config: "Configurações do Assistente alteradas",
  conversa: "Resposta do Assistente registrada",
  recursos: "Recursos do Assistente alterados",
  joinha: "Avaliação de resposta alterada",
  memoria_salva: "Preferência do Assistente salva",
  memoria_apagada: "Preferência do Assistente excluída",
  rascunho_lancamento: "Rascunho de lançamento preparado",
  pedido_lido_de_arquivo: "Pedido lido de arquivo",
  pedido_lido_aplicado: "Leitura de pedido aplicada",
  pedido_vivo_confirmado: "Pedido confirmado pelo Assistente",
  sugestao_permissoes: "Permissões sugeridas pelo Assistente",
};

/** Chaves de API (`iam/apikeys.go`, gravadas por `audit.LogSysDados`). */
export const ROTULOS_CHAVE: Record<string, string> = {
  ip_negado: "Chave de API usada de um endereço fora da lista permitida",
};
