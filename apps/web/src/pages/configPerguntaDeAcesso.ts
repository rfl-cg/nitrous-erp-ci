// CEL-17A: a pergunta do celular antes de mudar o acesso de um grupo, dizendo quem é afetado. O computador não pergunta.
import type { Schemas } from "@nitrous/api-client";
import type { QueryClient } from "@tanstack/react-query";
import { plural } from "../lib/format";
import { api } from "../lib/session";
import type { usePerguntaNoCelular } from "./secoesNoCelular";

type Editado = { permissoes: string[] | null; negadas?: string[] | null; tipo?: string; exige_duas_etapas?: boolean };

const doAcesso = (g: Editado) => JSON.stringify([[...(g.permissoes ?? [])].sort(), [...(g.negadas ?? [])].sort(), g.tipo || "papel", !!g.exige_duas_etapas]);

/** Há pessoas no grupo e o que se vai gravar muda o que elas podem (nome e descrição não contam). */
export const mudaOAcesso = (salvo: Schemas["Grupo"], edicao: Editado, alcanceSujo: boolean) => salvo.total_usuarios > 0 && (alcanceSujo || doAcesso(salvo) !== doAcesso(edicao));

export async function confirmarAlteracaoDeAcesso(qc: QueryClient, perguntar: ReturnType<typeof usePerguntaNoCelular>["perguntar"], grupo: Schemas["Grupo"]) {
  // melhor-esforço: sem os nomes, a pergunta diz quantas pessoas são
  const d = await qc.fetchQuery({ queryKey: ["grupo", grupo.id], networkMode: "always", retry: false, queryFn: () => api.call(api.client.GET("/grupos-acesso/{id}", { params: { path: { id: grupo.id } } })) }).catch(() => null);
  const nomes = d?.usuarios.map((u) => u.nome) ?? [];
  const quem = nomes.length ? `: ${nomes.slice(0, 5).join(", ")}${nomes.length > 5 ? ` e mais ${nomes.length - 5}` : ""}` : "";
  return perguntar("Alterar o acesso deste grupo?", `A alteração vale imediatamente para ${plural(grupo.total_usuarios, "pessoa", "pessoas")}${quem}.`, "Alterar acesso");
}
