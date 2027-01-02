// SAAS-03: as regras puras do serviço fora do plano. O dock, a gaveta, o Ctrl K, a faixa e a página do serviço usam as mesmas.
// A relação «permissão → serviço» vem do servidor (GET /conta/servicos); aqui não há cópia dela.
import type { Modulo, Sub } from "./modules";

export type ServicoDaConta = { codigo: string; nome: string; descricao: string; preco_mensal?: string | null; contratado: boolean };
export type ServicosDaConta = { ativo: boolean; servicos: ServicoDaConta[] | null; permissoes: Record<string, string> };

/** Permissão → código do serviço que a empresa não tem. Vazio com o bloqueio desativado ou sem resposta. */
export function permissoesForaDoPlano(dados: ServicosDaConta | undefined): Record<string, string> {
  if (!dados?.ativo) return {};
  const fora = new Set((dados.servicos ?? []).filter((s) => !s.contratado).map((s) => s.codigo));
  return Object.fromEntries(Object.entries(dados.permissoes ?? {}).filter(([, codigo]) => fora.has(codigo)));
}

/**
 * O serviço que trava a entrada do menu. Só trava quando TODAS as permissões que abrem a tela para a pessoa são de serviço fora
 * do plano: uma permissão da base basta para a tela continuar normal.
 */
export function servicoDoItem(fora: Record<string, string>, can: (perm: string) => boolean, item: Pick<Sub, "perm">): string | undefined {
  const minhas = (item.perm ?? "").split("|").filter((p) => p && can(p));
  return minhas.length > 0 && minhas.every((p) => fora[p]) ? fora[minhas[0]] : undefined;
}

/** O endereço de uma entrada do menu, com o parâmetro que a separa de outra no mesmo caminho. */
export const destinoDoItem = (item: Pick<Sub, "to" | "search">) => item.to + (item.search ? "?" + new URLSearchParams(item.search) : "");

/** As telas do menu que o serviço trava, na ordem do menu. */
export function telasDoServico(lista: readonly Pick<Modulo, "grupos">[], fora: Record<string, string>, can: (perm: string) => boolean, codigo: string): Sub[] {
  return lista.flatMap((m) => (m.grupos ?? []).flatMap((g) => g.itens)).filter((s) => servicoDoItem(fora, can, s) === codigo);
}
