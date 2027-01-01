// Formatos de /v1/plataforma/ia-consumo (api/internal/plataforma/ia_consumo.go). Campo ausente = não há o dado (nunca zero).
export type IAFuncao = { codigo: string; nome: string; mes_usd: number; chamadas: number; parada: boolean; controlavel: boolean };
export type IAEmpresaMes = { empresa_id: string; empresa: string; mes_usd: number; teto_empresa_usd: number; teto_sistema_usd?: number; teto_valido_usd: number; versao: number };
export type IALimiteGeral = { teto_mensal_usd?: number; parada_total: boolean; funcoes_paradas: string[]; versao: number };
export type IAConsumo = {
  mes: string; gasto_mes_usd: number; previsao_usd?: number; chamadas: number; custo_resposta_usd?: number; avaliadas: number; aprovadas_pct?: number;
  limites: IALimiteGeral; funcoes: IAFuncao[]; modelos: { modelo: string; mes_usd: number; chamadas: number }[]; empresas: IAEmpresaMes[];
  por_dia: { dia: string; funcoes: Record<string, number> }[];
};
