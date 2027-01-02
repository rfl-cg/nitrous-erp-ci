import { expect, type APIRequestContext } from "@playwright/test";
import { CONSOLE } from "./console";

// CD-37: preparo pela API do console, com o cabeçalho de `entrarComToken`.
type Cabecalho = { Authorization: string };

export async function idDaEmpresa(request: APIRequestContext, h: Cabecalho, nome: string) {
  const r = await request.get(`${CONSOLE}/v1/plataforma/empresas?q=${encodeURIComponent(nome)}`, { headers: h });
  expect(r.ok(), await r.text()).toBeTruthy();
  const itens = (await r.json()).itens as { id: string }[];
  expect(itens).toHaveLength(1);
  return itens[0].id;
}

export async function publicarNovidade(request: APIRequestContext, h: Cabecalho, empresa: string, titulo: string, texto: string) {
  const r = await request.post(`${CONSOLE}/v1/plataforma/novidades`, { headers: h, data: { titulo, texto, alvo: "algumas", empresas: [empresa] } });
  expect(r.status(), await r.text()).toBe(201);
  const pub = await request.post(`${CONSOLE}/v1/plataforma/novidades/${(await r.json()).id}/publicar`, { headers: h, data: { motivo: "publicação do teste" } });
  expect(pub.ok(), await pub.text()).toBeTruthy();
}

/** Só há uma pesquisa ativa por vez: encerra a que um teste anterior deixou (chamar com a trava «pesquisa» na mão). */
export async function encerrarPesquisaAtiva(request: APIRequestContext, h: Cabecalho) {
  const r = await request.get(`${CONSOLE}/v1/plataforma/pesquisas`, { headers: h });
  expect(r.ok(), await r.text()).toBeTruthy();
  for (const p of (await r.json()) as { id: string; ativa: boolean }[]) {
    if (p.ativa) expect((await request.post(`${CONSOLE}/v1/plataforma/pesquisas/${p.id}/encerrar`, { headers: h, data: { motivo: "encerramento do teste" } })).status()).toBe(204);
  }
}

export async function publicarPesquisa(request: APIRequestContext, h: Cabecalho, empresa: string, pergunta: string) {
  const r = await request.post(`${CONSOLE}/v1/plataforma/pesquisas`, { headers: h, data: { pergunta, alvo: "algumas", empresas: [empresa], motivo: "publicação do teste" } });
  expect(r.status(), await r.text()).toBe(201);
  return (await r.json()).id as string;
}
