// SAAS-03: quando avisar do limite do plano e com que texto. Só usuários e lojas têm limite cobrado (planos.ChecarLimite).
export type UsoDoPlano = { situacao: string; usuarios: number; lojas: number; max_usuarios?: number | null; max_lojas?: number | null };
export type RecursoLimitado = "usuarios" | "lojas";

const PERMITIDOS: Record<RecursoLimitado, string> = { usuarios: "usuários permitidos", lojas: "lojas permitidas" };

/** O aviso, ou undefined: só empresa ativa com limite, a partir de um a menos que o máximo. Uso desconhecido não vira aviso. */
export function avisoDeLimite(plano: UsoDoPlano | undefined, recurso: RecursoLimitado): { texto: string; atingido: boolean } | undefined {
  if (!plano || plano.situacao !== "ativa") return undefined;
  const max = recurso === "usuarios" ? plano.max_usuarios : plano.max_lojas;
  const uso = plano[recurso];
  if (max == null || uso == null || uso < max - 1 || (uso < max && max === 1)) return undefined;
  const nome = recurso === "usuarios" ? (max === 1 ? "usuário" : "usuários") : max === 1 ? "loja" : "lojas";
  if (uso >= max) return { atingido: true, texto: `A empresa atingiu o limite de ${max} ${nome} do plano. Nada é excluído.` };
  return { atingido: false, texto: `A empresa usa ${uso} dos ${max} ${PERMITIDOS[recurso]} no plano.` };
}
