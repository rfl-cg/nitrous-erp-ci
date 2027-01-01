// SAAS-05: cupons do Nitrous (respostas de /plataforma/cupons).
export type TipoCupom = "percentual" | "valor" | "meses_gratis" | "preco_mantido" | "teste_ampliado" | "modulo_incluido" | "liberacao";
export type SituacaoCupom = "ativo" | "programado" | "vencido" | "esgotado" | "pausado" | "encerrado";

export type Cupom = {
  id: string; codigo: string; tipo: TipoCupom; descricao: string; percentual?: string; valor?: string; meses?: number; dias?: number; servico?: string; plano?: string;
  ate?: string; sem_prazo: boolean; planos: string[]; valido_de?: string; valido_ate?: string; max_usos?: number; usos: number; um_por_cnpj: boolean;
  publico: "novas" | "todas"; acumulavel: boolean; parceiro?: string; estado: "ativo" | "pausado" | "encerrado"; situacao: SituacaoCupom; versao: number; link: string; criado_em: string;
};
export type CuponsPagina = { items: Cupom[]; total: number; page: number; per_page: number };
export type ResumoCupons = { ativos: number; empresas_com_cupom: number; liberadas_sem_pagamento: number; vencem_em_7_dias: number };
export type UsoCupom = {
  id: string; empresa_id: string; empresa: string; cnpj?: string; origem: "cadastro" | "console"; descricao: string; desconto?: string; vale_na_cobranca: boolean;
  em: string; inicio: string; fim?: string; retirado_em?: string; retirado_motivo?: string;
};
export type UsosPagina = { items: UsoCupom[]; total: number; page: number; per_page: number };
export type Retirada = { situacao_restaurada: boolean };
