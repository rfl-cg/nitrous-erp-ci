import { ApiError } from "@nitrous/api-client";
import assert from "node:assert/strict";
import test from "node:test";
import { carregar, instalarIndexedDB } from "./offline-ambiente.mjs";

// A carga montada no celular para outro entregador não vem em «minhas» (`sincronizarEntregas`, `lib/offline/entregas.ts`): enquanto está aberta,
// fica no aparelho de quem montou. Coberto aqui sem navegador porque a correção e a divisão do módulo vieram de ramos diferentes.

instalarIndexedDB();
const { api } = await carregar("lib/session.ts");
const { cargasLocais, guardarCarga, sincronizarEntregas } = await carregar("lib/offline/entregas.ts");

/** Servidor de mentira: «minhas» vem vazia e `GET /entregas/{id}` responde o que o teste puser (valor, ou erro a lançar). */
let porId = () => null;
api.client.GET = (caminho, o) => ({ caminho, id: o?.params?.path?.id });
api.call = async ({ caminho, id }) => {
  if (caminho === "/entregas") return { items: [] };
  const r = porId(id);
  if (r instanceof Error) throw r;
  return r;
};

const carga = (status) => ({ id: "c1", status, paradas: [] });
let n = 0;
/** Um aparelho novo com a carga `c1` recém-montada. */
async function comCargaMontada() {
  const e = { tenant_id: "t", user_id: `u${++n}`, loja_id: "l" };
  await guardarCarga(e, { ...carga("separando"), montada_aqui: true });
  return e;
}

test("a carga montada aqui e ainda aberta fica no aparelho, com a marca", async () => {
  const e = await comCargaMontada();
  porId = () => carga("pronta");
  await sincronizarEntregas(e);
  await sincronizarEntregas(e);
  assert.deepEqual((await cargasLocais(e)).map((c) => [c.id, c.status, c.montada_aqui]), [["c1", "pronta", true]]);
});

test("a resposta do servidor não traz a marca: guardar de novo não a apaga", async () => {
  const e = await comCargaMontada();
  await guardarCarga(e, carga("pronta"));
  assert.equal((await cargasLocais(e))[0].montada_aqui, true);
});

test("concluída ou cancelada, a carga montada aqui sai", async () => {
  for (const status of ["concluida", "cancelada"]) {
    const e = await comCargaMontada();
    porId = () => carga(status);
    await sincronizarEntregas(e);
    assert.deepEqual(await cargasLocais(e), [], status);
  }
});

test("sem permissão ou apagada (403, 404) sai; sem rede ou erro do servidor, nada muda", async () => {
  for (const status of [403, 404]) {
    const e = await comCargaMontada();
    porId = () => new ApiError(status, {});
    await sincronizarEntregas(e);
    assert.deepEqual(await cargasLocais(e), [], String(status));
  }
  const e = await comCargaMontada();
  porId = () => new ApiError(500, {});
  await assert.rejects(sincronizarEntregas(e));
  assert.equal((await cargasLocais(e)).length, 1);
});
