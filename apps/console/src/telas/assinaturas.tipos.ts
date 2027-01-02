// CD-32 e CD-10: formatos de /plataforma/assinaturas, /receita e /cobranca.

export type EstadoFatura = "a_enviar" | "aberta" | "paga" | "vencida" | "cancelada" | "estornada" | "isenta" | "contestada";

export type MensalidadeLinha = {
  empresa_id: string; empresa: string; plano: string; plano_nome: string; ciclo: "mensal" | "anual"; assinatura: "aguardando" | "ativa" | "cancelada";
  somente_consulta: boolean; cancela_no_fim: boolean; divergencia: boolean;
  fatura_id?: string; estado?: EstadoFatura; valor?: string; vencimento?: string; forma?: string; link?: string; dias_atraso?: number;
};
export type MensalidadesPagina = { items: MensalidadeLinha[]; total: number; page: number; per_page: number };

export type Fatura = {
  id: string; tipo: "mensalidade" | "proporcional" | "avulsa"; competencia: string; descricao: string; valor: string; desconto: string;
  vencimento: string; estado: EstadoFatura; link?: string; forma?: string; estornado: string; estorno_url?: string; nota_id?: string;
  nota_situacao?: "pendente" | "rascunho" | "emitida" | "erro"; divergencia?: string;
};

export type Assinatura = {
  linha: MensalidadeLinha; valor: string; valor_proximo?: string; adicionais: { servico: string; nome: string; valor: string }[];
  proximo_vencimento?: string; pago_ate?: string; desconto_percentual?: string; desconto_valor?: string; desconto_ate?: string;
  cancelamento_motivo?: string; isenta: boolean; faturas: Fatura[];
};

export type Receita = {
  mes: string; tem_dados: boolean; recorrente?: string; recorrente_mes_anterior?: string; pagantes: number; valor_medio?: string;
  recebido_mes?: string; mensalidades_pagas: number; mensalidades: number; em_atraso?: string; empresas_em_atraso: number;
  cancelamentos: number; cancelamento_pct?: number;
  serie: { mes: string; existentes: string; novos: string }[];
  previsao: { mes: string; valor: string }[];
};

export type Regua = { aviso_antes_dias: number; aviso_depois_dias: number; restringir_dias: number };
export type EstadoDaCobranca = {
  estado: { modo: "desligada" | "sandbox" | "producao"; variaveis_faltam: string[]; simulada: boolean; eventos_com_erro: number; divergencias: number; ultimo_aviso_em?: string };
  regua: Regua;
};
