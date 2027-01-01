import type { CatalogoPlanos, CustosPlataforma, PlanoCatalogo } from "../tipos";

// SAAS-01B: o contrato completo do catálogo (SAAS-01A). Estende os tipos mínimos que as outras telas já usam.

/** Valores em reais chegam como texto decimal; ausente = não definido (preço) ou sem limite. */
export type Plano = PlanoCatalogo & {
  preco_mensal?: string; preco_anual?: string; max_notas_mes?: number; max_mensagens_mes?: number; max_ia_brl_mes?: string; max_armazenamento_bytes?: number;
  destaque: boolean; visivel_cadastro: boolean; todos_servicos: boolean; contratos_antigos: number; padrao: boolean;
};
export type Catalogo = Omit<CatalogoPlanos, "itens"> & { itens: Plano[] };

export type Servico = { codigo: string; nome: string; descricao: string; preco_mensal?: string; ordem: number; ativo: boolean; depende: string[]; planos: string[]; atualizado_em?: string };
export type Servicos = { itens: Servico[] };

export type EmpresaAfetada = { id: string; nome: string; situacao: string; isenta: boolean; congelada: boolean; preco_afetado: boolean; perde_limites: string[]; perde_servicos: string[];
  preco_mensal_antes?: string; preco_mensal_depois?: string; preco_anual_antes?: string; preco_anual_depois?: string };
export type Previa = { empresas: EmpresaAfetada[]; total: number; com_reducao: number; exige_confirmacao: boolean; versao: string };

/** «Custos»: o que explica uma receita zerada em cada plano. */
export type CustosComContratos = Omit<CustosPlataforma, "planos"> & { planos: (CustosPlataforma["planos"][number] & { contratos_antigos: number; ativas_sem_preco: number; atualizado_em: string })[] };
