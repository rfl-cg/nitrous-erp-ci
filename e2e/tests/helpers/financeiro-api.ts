// A preparação do Financeiro pela API que os specs repetiam: o plano de contas padrão, a forma de pagamento por tipo e a conta bancária.
// Os códigos do plano padrão, o tipo da forma e o formato da lista de contas moram só aqui (eram 35 specs). O `post` do lançamento fica no spec.

/** O que a preparação precisa da API: o `get` de `apiLogada`/`empresaPorApi` (helpers/empresa.ts). */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type LeituraApi = { get: (p: string) => Promise<any> };

/** Os códigos do plano de contas que a empresa nova já traz. */
export const PLANO_PADRAO = { receita: "2.1.1", despesa: "1.1.1", tributos: "1.1.16" } as const;
export type PlanoPadrao = keyof typeof PLANO_PADRAO;

/** A lista, venha ela pura ou em `{ items }` (a conta bancária pagina, o resto não). */
function itens<T>(resposta: T[] | { items?: T[] }): T[] {
  return Array.isArray(resposta) ? resposta : (resposta.items ?? []);
}

/** O id da conta do plano padrão: `receita` («2.1.1»), `despesa` («1.1.1») ou `tributos` («1.1.16»). */
export async function planoDeContas(api: LeituraApi, qual: PlanoPadrao): Promise<string> {
  const codigo = PLANO_PADRAO[qual];
  const plano = itens((await api.get("/financeiro/plano-contas")) as { id: string; codigo: string }[]).find((p) => p.codigo === codigo);
  if (!plano) throw new Error(`plano de contas «${codigo}» (${qual}) não veio na empresa`);
  return plano.id;
}

/** O id da forma de pagamento do tipo (`boleto`, `dinheiro`, `cartao_credito`…). `caminho`: a listagem do módulo de vendas (`/formas-pagamento`, mesmos ids) para o spec que sempre leu por ela. */
export async function formaDePagamento(api: LeituraApi, tipo: string, caminho = "/financeiro/formas-pagamento"): Promise<string> {
  const forma = itens((await api.get(caminho)) as { id: string; tipo: string }[]).find((f) => f.tipo === tipo);
  if (!forma) throw new Error(`forma de pagamento do tipo «${tipo}» não veio na empresa`);
  return forma.id;
}

/** O id da primeira conta bancária (a que a empresa nova já tem). */
export async function contaBancaria(api: LeituraApi): Promise<string> {
  const conta = itens((await api.get("/financeiro/contas-bancarias")) as { id: string }[])[0];
  if (!conta) throw new Error("a empresa não tem conta bancária");
  return conta.id;
}
