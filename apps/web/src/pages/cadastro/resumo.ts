// SAAS-04: o que a etapa do plano mostra. Os valores são os do catálogo (texto decimal com 2 casas) somados em centavos; o servidor
// refaz a conta e é quem grava.
import type { Schemas } from "@nitrous/api-client";
import { paraCentavos } from "../../lib/numeros";

export type Catalogo = Schemas["CatalogoDoCadastro"];
export type Ciclo = "mensal" | "anual";

const centavos = (v: string) => paraCentavos(Number(v));

/** Os serviços escolhidos com as dependências deles. */
export function comDependencias(c: Catalogo, escolhidos: readonly string[]): Set<string> {
  const porCodigo = new Map((c.servicos ?? []).map((s) => [s.codigo, s]));
  const todos = new Set<string>();
  const fila = [...escolhidos];
  while (fila.length) {
    const codigo = fila.shift()!;
    const s = porCodigo.get(codigo);
    if (!s || todos.has(codigo)) continue;
    todos.add(codigo);
    fila.push(...(s.depende ?? []));
  }
  return todos;
}

export function resumir(c: Catalogo, codigoPlano: string, ciclo: Ciclo, escolhidos: readonly string[]) {
  const plano = (c.planos ?? []).find((p) => p.codigo === codigoPlano);
  if (!plano) return null;
  const marcados = comDependencias(c, escolhidos);
  const extras = (c.servicos ?? []).filter((s) => marcados.has(s.codigo) && !(plano.servicos ?? []).includes(s.codigo));
  const preco = ciclo === "anual" ? plano.preco_anual : plano.preco_mensal;
  const valorPlano = preco === undefined ? null : centavos(preco);
  const valorServicos = extras.every((s) => s.preco_mensal !== undefined) ? extras.reduce((t, s) => t + centavos(s.preco_mensal!), 0) : null;
  return { plano, extras, valorPlano, valorServicos };
}
