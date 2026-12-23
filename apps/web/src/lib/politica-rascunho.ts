import type { Schemas } from "@nitrous/api-client";
import { api } from "./session";

// PERM-24: o rascunho da política de acesso (docs/modulos/permissoes-v2.md §24.1) é um só por administrador e o servidor troca a lista inteira.
// Para o editor de grupo acrescentar um grupo sem apagar os outros, lê o rascunho de hoje, troca (ou põe) o grupo e grava a lista.

type GrupoRascunho = Schemas["PoliticaRascunhoGrupoInput"];

export async function guardarNoRascunho(grupo: GrupoRascunho): Promise<Schemas["PoliticaRascunho"]> {
  const atual = await api.call(api.client.GET("/acesso/politica/rascunho"));
  const demais: GrupoRascunho[] = atual.grupos
    .filter((g) => g.id !== grupo.grupo_id)
    .map((g) => ({ grupo_id: g.id, nome: g.nome, tipo: g.tipo, permissoes: g.permissoes, negadas: g.negadas, descricao: g.descricao ?? undefined, exige_duas_etapas: g.exige_duas_etapas }));
  return api.call(api.client.PUT("/acesso/politica/rascunho", { body: { grupos: [...demais, grupo] } }));
}
