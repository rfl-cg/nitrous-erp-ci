// Formatos das respostas de /v1/plataforma/* (api/internal/plataforma). Só os campos que as telas usam.
export type Eu = { email: string; nome: string; ambiente: string; host: string; sessao_expira_em: string; versao: string; papel?: string; telas?: string[] };
export type Alerta = { nivel: "critico" | "atencao" | "info"; area: string; titulo: string; detalhe: string };
export type Saude = { nome: string; estado: "ok" | "atencao" | "critico" | "indisponivel" };

export type VisaoGeral = {
  gerado_em: string;
  semaforo: "verde" | "amarelo" | "vermelho";
  titulo: string;
  resumo: string;
  saude: Saude[];
  empresas: { ativas: number; em_teste: number; suspensas: number; total: number };
  cadastros: { hoje: number; dias_7: number; dias_30: number; serie_30_dias: { dia: string; n: number }[] };
  usuarios_ativos_hoje: number;
  notas: { hoje: number; rejeitadas: number; em_contingencia: number };
  vendas: { hoje: number; empresas: number };
  erros: { configurado: boolean; abertos: number };
  ia: { custo_hoje_usd: number; empresas_no_teto: number };
  alertas: Alerta[];
};

export type EmpresaResumo = {
  id: string; nome: string; razao_social: string; cnpj: string; cidade: string; uf: string; plano: string; situacao: string; teste_ate?: string; criada_em: string;
  ultimo_acesso?: string; usuarios: number; lojas: number; pedidos_mes: number; notas_mes: number; espaco_bytes: number;
};
export type EmpresasPagina = {
  itens: EmpresaResumo[]; total: number; pagina: number; por_pagina: number;
  resumo: { ativas: number; em_teste: number; teste_termina_em_7_dias: number; suspensas: number; canceladas_30_dias: number; total: number };
};
export type SuporteDaEmpresa = { ligado: boolean; permitido: boolean; situacao: string; acessos: { id: string; quem: string; motivo: string; criado_em: string; expira_em: string; encerrado_em?: string; consultas: number }[] };
export type EmpresaDetalhe = EmpresaResumo & {
  situacao_em: string; admin_nome: string; admin_email: string; lojas_lista: { id: string; nome: string; razao_social: string; cnpj: string; ativa: boolean }[];
  linha_do_tempo: { quando?: string; tipo: string; texto: string }[]; acoes_possiveis: string[];
};

export type AmostraVPS = { disponivel: boolean; coletado_em: string; cpu_pct: number; nucleos: number; mem_total: number; mem_usada: number; disco_total: number; disco_usado: number; load1: number; rede_rx_bps: number; rede_tx_bps: number; uptime_seg: number };
export type Vencimento = { chave: string; titulo: string; detalhe: string; vence_em?: string; dias?: number; editavel: boolean };
export type Conteiner = { nome: string; imagem: string; versao: string; estado: string; situacao: string; saude: "ok" | "atencao" | "critico"; criado_em: string };
export type VPS = {
  agora: AmostraVPS; cpu_pico_24h_pct: number; serie_24h: { em: string; cpu_pct: number; mem_pct: number; load1: number }[];
  conteineres: Conteiner[]; conteineres_disponivel: boolean; vencimentos: Vencimento[];
  producao: { versao: string; commit: string; subiu_em: string; ultima_migration: string; migration_aplicada_em?: string };
  alertas: Alerta[];
};

export type Banco = {
  tamanho_bytes: number; conexoes: { total: number; maximo: number; ativas: number };
  maiores_tabelas: { tabela: string; bytes: number; linhas_estimadas: number }[];
  por_empresa: { id: string; nome: string; bytes: number; fracao: number }[];
  consultas_lentas: { consulta: string; chamadas: number; media_ms: number; total_ms: number }[];
  pg_stat_statements: boolean; versao_postgres: string;
  backup: {
    configurado: boolean; ultimo?: ArquivoDeBackup; ultimo_agendado?: ArquivoDeBackup; recentes: ArquivoDeBackup[]; idade_horas?: number; atrasado: boolean;
    copia_externa: { configurada: boolean; ultimo_ok?: string; detalhe: string; atrasada: boolean }; teste_restauracao?: { em: string; ok: boolean; duracao_segundos: number };
  };
  alertas: Alerta[];
  indices_sem_uso: { indice: string; tabela: string; bytes: number }[];
  estatisticas_desde?: string;
  consultas_bloqueadas: { processo: number; operacao: string; segundos: number; bloqueada_por: number }[];
  crescimento: { id: string; nome: string; bytes: number; variacao_bytes?: number; desde?: string }[];
  copia_github: { configurado: boolean; disponivel: boolean; arquivo?: string; em?: string; atrasada: boolean };
  rotina: RotinaDeBackup;
};

export type ArquivoDeBackup = { nome: string; bytes: number; em: string; origem: "agendada" | "deploy" | "sob_demanda" };
export type RotinaDeBackup = {
  instalada: boolean; sinal_em?: string;
  pedidos: { tipo: "backup" | "restauracao"; situacao: "nenhum" | "aguardando" | "em_execucao"; pedido_em?: string; ultimo_em?: string; ultimo_ok: boolean; ultima_duracao_segundos?: number }[];
};

export type Erros = {
  agora: { requisicoes: number; erros_5xx: number; p50_ms: number; p95_ms: number };
  requisicoes_por_minuto: number; pico_requisicoes_por_minuto: number; p50_ms: number; p95_ms: number; taxa_5xx_pct: number;
  serie_24h: { em: string; requisicoes: number; p95_ms: number; erros_5xx: number }[];
  rotas_lentas: { rota: string; requisicoes: number; erros_5xx: number; p95_ms: number }[];
  sentry: { configurado: boolean; disponivel: boolean; atualizado_em?: string; problemas: { codigo: string; titulo: string; local: string; eventos: number; usuarios_afetados: number; visto_por_ultimo: string; link?: string }[] };
  medindo_desde: string;
};

export type Fiscal = {
  notas_hoje: number; nfe_hoje: number; nfce_hoje: number; nfse_hoje: number; rejeitadas_hoje: number; em_contingencia: number; empresas_em_contingencia: number;
  sem_csc: { empresa_id: string; empresa: string }[];
  por_dia: { dia: string; nfe: number; nfce: number; nfse: number }[];
  rejeicoes_7_dias: { codigo: number; motivo: string; notas: number; empresas: number }[];
  certificados_vencendo: { empresa_id: string; empresa: string; tipo: string; valido_ate: string; dias: number; faixa: string }[];
  certificados_total: number;
  por_uf: { uf: string; notas_24h: number; rejeitadas_24h: number; contingencia: number; estado: string }[];
};

export type IAMensagens = {
  custo_hoje_usd: number; media_7_dias_usd: number;
  por_empresa: { empresa_id: string; empresa: string; custo_usd: number; teto_usd: number; chamadas: number; no_teto: boolean }[];
  no_teto: { empresa_id: string; empresa: string; custo_usd: number; teto_usd: number }[];
  por_dia: { dia: string; custo_usd: number }[];
  deepseek: { configurado: boolean; disponivel: boolean; moeda?: string; saldo?: number; dias_restantes?: number };
  email: { enviados_hoje: number; promocao: number; sistema: number; cota_diaria: number; restante: number; ultimos_7_dias: { dia: string; enviados: number }[] };
  whatsapp: { configurado: boolean; conectado: boolean; detalhe: string; enviadas_hoje: number; falhas_hoje: number; pendentes: number };
  telegram: { configurado: boolean; conectado: boolean; bot: string; webhook_ok: boolean; detalhe: string; vinculos_equipe: number; vinculos_clientes: number; empresas_com_vinculo: number; bots_proprios: number; bots_com_erro: number; enviadas_hoje: number; falhas_hoje: number; pendentes: number };
  teto_padrao_usd: number;
};

export type Auditoria = { itens: { id: string; quando: string; quem: string; acao: string; acao_nome: string; alvo_tipo: string; empresa_id?: string; alvo: string; motivo: string; ip: string }[]; total: number; pagina: number; por_pagina: number };

// ---------- Fase 2: negócio (CD-08 a CD-14) ----------
export type FunilCadastro = {
  dias: number; desde: string; maior_queda: string; nota: string;
  etapas: EtapaFunil[];
  /** SAAS-08: das mesmas empresas, do plano ao primeiro pagamento. */
  cobranca: EtapaFunil[];
};
export type EtapaFunil = { ordem: number; etapa: string; empresas: number; pct_do_inicio: number; pct_da_anterior: number };

export type UsoProduto = {
  janela_dias: number; usuarios_hoje: number; usuarios_7_dias: number; usuarios_30_dias: number; empresas_7_dias: number; empresas_30_dias: number; empresas_ativas_ou_em_teste: number;
  por_dia: { dia: string; usuarios: number; empresas: number }[];
  modulos: { modulo: string; eventos: number; empresas: number; usuarios: number; pct_empresas: number }[];
  sem_uso: string[];
  em_risco: { empresa_id: string; empresa: string; plano: string; situacao: string; atividade_atual: number; atividade_anterior: number; queda_pct: number; ultima_atividade?: string; motivo: string }[];
  nota: string;
};

export type ConfigCustos = { fixos: { chave: string; nome: string; brl: number }[]; usd_brl: number; gb_brl: number; mensagem_brl: number; planos_brl: Record<string, number> };
export type CustosPlataforma = {
  mes: string; versao: string; config: ConfigCustos; informado: boolean; fixos_brl: number; ia_mes_brl: number; ia_mes_usd: number; espaco_brl: number; mensagens_brl: number; total_brl: number; receita_brl: number; margem_pct?: number;
  empresas: { empresa_id: string; empresa: string; plano: string; situacao: string; infra_brl: number; espaco_brl: number; ia_brl: number; mensagens_brl: number; total_brl: number; receita_brl: number; margem_pct?: number; espaco_bytes: number; mensagens: number; ia_usd: number }[];
  planos: { plano: string; empresas_pagantes: number; preco_brl: number; receita_brl: number; custo_brl: number; margem_pct?: number; prejuizo: boolean }[];
  alertas: Alerta[]; nota: string;
};

export type SegurancaPlataforma = {
  forca_bruta_24h: number; tentativas_24h: number; bloqueios_24h: number; bloqueios_7_dias: number; varreduras_24h: number; falhas_2fa_24h: number;
  usuarios_ativos: number; usuarios_2fa: number; adocao_2fa_pct: number; sessoes_ativas: number; empresas_sem_2fa: number;
  por_dia: { dia: string; forca_bruta: number; bloqueios: number; varreduras: number }[];
  redes_suspeitas: { rede: string; alertas: number; empresas: number; ultima_em: string }[];
  empresas: { empresa_id: string; empresa: string; alertas_7_dias: number; usuarios: number; usuarios_2fa: number; sessoes_ativas: number }[];
  varreduras_ci: { disponivel: boolean; detalhe: string }; waf_cloudflare: { disponivel: boolean; detalhe: string }; alertas: Alerta[];
  cofre: CofreChaves;
};

/** SEG-16: rotação da chave do cofre (certificados, senhas, CSC, tokens). Só números. */
export type CofreChaves = { disponivel: boolean; detalhe: string; chave_atual: number; total: number; em_chave_anterior: number; por_chave: Record<string, number>; chaves_ausentes: number[] };

export type IntegracoesPlataforma = {
  total: number; conectadas: number; com_problema: number; tokens_vencendo: number; webhooks_falhando: number; nota: string; alertas: Alerta[];
  itens: { empresa_id: string; empresa: string; tipo: "canal" | "banco" | "webhook" | "pagamento"; nome: string; estado: string; situacao: "ok" | "atencao" | "critico"; aviso?: string; expira_em?: string; dias_para_expirar?: number; ultima_sync_em?: string; falhas: number }[];
};

export type ChamadoResumo = { id: string; numero: number; empresa_id: string; empresa: string; assunto: string; estado: "aberto" | "respondido" | "resolvido"; autor: string; criado_em: string; atualizado_em: string; mensagens: number };
export type FilaSuporte = { abertos: number; respondidos: number; resolvidos: number; itens: ChamadoResumo[] };
export type ChamadoDetalhe = ChamadoResumo & { conversa: { autor: "empresa" | "plataforma"; nome: string; texto: string; quando: string }[] };
export type AvisoConsole = { id: string; titulo: string; texto: string; nivel: "info" | "atencao" | "manutencao"; inicio_em: string; termina_em: string; alvo: "todas" | "algumas"; empresas: string[]; estado: "agendado" | "no_ar" | "encerrado"; criado_por: string; criado_em: string };

// ---------- Fase 3: operação (CD-15, CD-16, CD-18, CD-20) ----------
export type FilaStatus = { fila: string; nome: string; pendentes: number; com_erro: number; mais_antigo_em?: string; ultima_execucao_em?: string; situacao: "ok" | "atencao" | "critico"; reprocessavel: boolean; porque_nao?: string };
export type FilaEmpresa = { fila: string; empresa_id: string; empresa: string; pendentes: number; com_erro: number };
export type TarefaAgendada = { nome: string; detalhe: string; ultima_execucao_em?: string; situacao: "ok" | "atencao" | "critico" };
export type FilasPlataforma = { gerado_em: string; filas: FilaStatus[]; empresas: FilaEmpresa[]; tarefas: TarefaAgendada[]; pendentes: number; com_erro: number; alertas: Alerta[]; nota: string };
export type ReprocessarSaida = { reprocessados: number; ignorados: number };

export type EmpresaRef = { id: string; nome: string };
export type RecursoPlataforma = { chave: string; nome: string; descricao: string; estado: "desligado" | "algumas" | "todas"; empresas: EmpresaRef[]; alcance: number; atualizado_em: string; atualizado_por: string };

export type ConfigResumo = { ativo: boolean; hora: number; alertas: boolean };
export type AlertaEnviado = { nivel: string; area: string; titulo: string; primeiro_em: string; ultimo_envio: string; envios: number; resolvido_em?: string };
export type ResumoEstado = { config: ConfigResumo; ultimo_envio_em?: string; destinatarios: string[]; email_ativo: boolean; whatsapp: string; alertas_recentes: AlertaEnviado[] };
export type EnviarResumoSaida = { enviado: boolean; para: string; aviso?: string };

export type PedidoLGPD = { id: string; empresa_id: string; empresa: string; tipo: "exportacao" | "exclusao"; solicitante: string; estado: "aberto" | "em_andamento" | "concluido" | "recusado"; prazo_em: string; vencido: boolean; resposta?: string; criado_por: string; criado_em: string; concluido_em?: string };
export type EmpresaRetencao = { empresa_id: string; empresa: string; cancelada_em: string; dias_cancelada: number; tem_pedido_aberto: boolean };
export type LGPDPlataforma = { pedidos: PedidoLGPD[]; abertos: number; vencidos: number; retencao_dias: number; retencao: EmpresaRetencao[]; nota: string };
export type AcessosConsole = { itens: Auditoria["itens"]; total: number; pagina: number; por_pagina: number; nota: string };

export type PlanoCatalogo = { codigo: string; nome: string; descricao: string; max_usuarios?: number; max_lojas?: number; modulos: string[]; ordem: number; ativo: boolean; empresas: number; atualizado_em: string };
export type CatalogoPlanos = { itens: PlanoCatalogo[]; teste_dias: number; teste_dias_versao: string };

export type MelhoriaTipo = "ideia" | "bug" | "sentry" | "outro";
export type MelhoriaStatus = "nova" | "em_construcao" | "em_producao" | "fechada";
export type MelhoriaItem = {
  numero: number; titulo: string; tipo: MelhoriaTipo; status: MelhoriaStatus; etiquetas: string[]; autor: string; comentarios: number;
  criada_em: string; atualizada_em: string; url: string;
};
export type MelhoriaLista = {
  configurado: boolean; disponivel: boolean; repo: string; atualizado_em?: string; itens: MelhoriaItem[]; total: number; pagina: number; por_pagina: number;
  contagem: { nova: number; em_construcao: number; em_producao: number; fechada: number };
};
export type MelhoriaDetalhe = MelhoriaItem & { corpo: string; lista_comentarios: { autor: string; corpo: string; criado_em: string }[] };
export type MelhoriaCriada = { numero: number; url: string; imagem?: string };
// WA-03: operação do WhatsApp da plataforma e o sino do console.
export type ConexaoWhatsApp = { instancia: string; da_plataforma: boolean; estado: string; situacao: "conectado" | "conectando" | "desconectado" | "desconhecido"; desde?: string; em_queda: boolean; queda_em?: string };
export type ConsumoDia = {
  dia: string; codigos_whatsapp: number; codigos_email: number; recuperacao: number; segundo_fator: number; confirmacao: number;
  falhas: number; recebidas: number; respondidas: number; erros_assistente: number;
};
export type WhatsAppOperacao = {
  configurado: boolean; ao_vivo?: boolean; plataforma: ConexaoWhatsApp;
  hoje: ConsumoDia; total_periodo: ConsumoDia; dias: ConsumoDia[]; transicoes: { instancia: string; de: string; para: string; em: string }[]; retencao_dias: number;
};
export type ItemSino = { id: string; quando: string; nivel: "critico" | "atencao" | "info"; area: string; titulo: string; detalhe: string; lido_em?: string };
export type Sino = { nao_lidos: number; itens: ItemSino[] };

export type IncidenteStatus = { id: string; tipo: "incidente" | "manutencao"; impacto: "degradado" | "fora" | "manutencao"; titulo: string; componentes: string[]; inicio: string; fim?: string; atualizacoes: { em: string; texto: string }[]; aviso_no_erp?: boolean };
export type StatusConsole = { publicada: boolean; link: string; verificado_em?: string; componentes: { id: string; nome: string; estado: "operacional" | "degradado" | "fora" | "manutencao" | "sem_informacao" | "sem_medicao" }[]; incidentes: IncidenteStatus[]; disponibilidade: { mes: string; percentual: number; minutos_fora: number; minutos_manutencao: number; medido_desde: string; parcial: boolean }[] };

export type Passkeys = {
  ligada: boolean;
  disponivel: boolean;
  itens: { id: string; nome: string; criada_em: string; usada_em: string | null; revogada_em: string | null; revogada_motivo?: "senha" | "duas-etapas" }[];
};

// CD-45 e CD-46 (SEG-77): proteção, prazos (chaves e obrigações) e termos.
export type BloqueioEndereco = { id: string; endereco: string; motivo: string; criado_em: string; criado_por: string; expira_em?: string };
export type Protecao = { endereco_atual: string; bloqueio_desligado: boolean; bloqueios: BloqueioEndereco[]; somente_leitura: { ligada: boolean; motivo: string; desde?: string } };
export type Prazo = {
  id: string; tipo: "chave" | "obrigacao"; titulo: string; local: string; observacao: string; vence_em: string;
  repete: "" | "mensal" | "trimestral" | "anual"; aviso_dias: number; dias: number; situacao: "vencido" | "proximo" | "em_dia" | "concluido"; concluido_em?: string;
};
export type VersaoDosTermos = { id: string; versao: number; titulo: string; texto: string; publicado_em: string; publicado_por: string; retirado_em?: string; aceites: number };
export type TermosConsole = { versoes: VersaoDosTermos[] };

export type PreviaBloqueio = { endereco: string; sessoes: number; empresas: string[] };
