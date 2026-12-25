import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { registerHooks } from "node:module";
import test from "node:test";

// Corrida do LX-07: a resposta de um envio (ou a sincronização) chegando enquanto a pessoa registra a ação seguinte. O armazém do aparelho
// vira um Map na memória, com uma volta do laço de eventos por operação (como o IndexedDB), e a API é um dublê.
const dados = new Map();
const volta = () => new Promise((ok) => setImmediate(ok));
globalThis.__armazem = (nome, e) => {
  const pre = `${nome}/${e.user_id}/`;
  return {
    listar: async () => (await volta(), [...dados].filter(([k]) => k.startsWith(pre)).map(([, v]) => structuredClone(v))),
    ler: async (id) => (await volta(), structuredClone(dados.get(pre + id))),
    gravar: async (id, v) => (await volta(), dados.set(pre + id, structuredClone(v)), true),
    apagar: async (id) => (await volta(), dados.delete(pre + id), true),
    // ler e gravar numa transação só, como o `colecao().mudar`: nada entra no meio
    mudar: async (id, f) => {
      await volta();
      const v = f(structuredClone(dados.get(pre + id)));
      if (v === null) dados.delete(pre + id);
      else if (v !== undefined) dados.set(pre + id, structuredClone(v));
      return true;
    },
  };
};
const modulo = (codigo) => ({ url: `data:text/javascript,${encodeURIComponent(codigo)}`, shortCircuit: true });
registerHooks({
  resolve(spec, contexto, proximo) {
    if (spec.endsWith("/armazem")) return modulo("export const colecao = (n, e) => globalThis.__armazem(n, e); export const meta = (n, e) => { const c = colecao('meta', e); return { ler: () => c.ler(n), gravar: (v) => c.gravar(n, v) }; }; export const aparelhoApagado = () => false; export const exigirGravado = (gravou) => { if (!gravou) throw new Error('armazem indisponivel'); };");
    if (spec.endsWith("/session")) return modulo("export const api = { client: { GET: (caminho, o) => o?.params?.path ? caminho.replace('{id}', o.params.path.id) : caminho }, call: (c) => globalThis.__api.ler(c), fetch: (r) => globalThis.__api.enviar(r) };");
    if (spec.startsWith(".") && !/\.[a-z]+$/.test(spec) && existsSync(new URL(`${spec}.ts`, contexto.parentURL))) return proximo(`${spec}.ts`, contexto);
    return proximo(spec, contexto);
  },
});
globalThis.Request = class {
  constructor(url, init) {
    Object.assign(this, init, { url });
  }
};

const { aoMudarCargas, cargasLocais, enviarEntrega, guardarCarga, registrar, sincronizarEntregas } = await import("../src/lib/offline/entregas.ts");
const { filaCampo } = await import("../src/lib/offline/fila.ts");

const ID = "01a27ca0-1b64-7896-85da-a43859604877";
const carga = (status, id = ID) => ({ id, status, paradas: [{ id: "p1", status: "pendente", itens: [{ id: "i1", quantidade: "1.000", separado: "1.000" }] }] });
let dono = 0;
const novoDono = () => ({ user_id: `u${++dono}`, loja_id: "l" });
const adiada = () => {
  let solta;
  const espera = new Promise((ok) => (solta = ok));
  return { espera, solta };
};
const resposta = (corpo) => new Response(JSON.stringify(corpo), { status: 200, headers: { "Content-Type": "application/json" } });
const voltas = async (n) => {
  for (let i = 0; i < n; i++) await volta();
};

test("a resposta da separação não apaga o «Sair para entrega» registrado enquanto ela chegava, e o «sair» sobe na mesma hora", async () => {
  // a resposta chega em cada um dos momentos possíveis do registro seguinte
  for (let momento = 0; momento < 30; momento++) {
    const e = novoDono();
    const chamadas = [];
    const separacao = adiada();
    globalThis.__api = {
      enviar: async (r) => {
        const acao = r.url.split("/").at(-1);
        chamadas.push(acao);
        if (acao === "separacao") await separacao.espera;
        return resposta(carga(acao === "sair" ? "em_rota" : "pronta"));
      },
    };
    await guardarCarga(e, carga("separando"));
    await registrar(e, ID, { tipo: "papel" });
    const rodada = filaCampo(e).processar(enviarEntrega(e));
    while (!chamadas.length) await volta();

    const situacoes = [];
    const solta = aoMudarCargas(() => void cargasLocais(e).then((l) => situacoes.push(l[0]?.status)));
    const sair = registrar(e, ID, { tipo: "sair" }).then(() => filaCampo(e).processar(enviarEntrega(e))); // o motor tenta subir o item novo
    await voltas(momento);
    separacao.solta();
    await Promise.all([rodada, sair]);
    await voltas(3);
    solta();

    assert.equal((await cargasLocais(e))[0].status, "em_rota", `momento ${momento}`);
    assert.deepEqual(chamadas, ["separacao", "sair"], `momento ${momento}: envios`);
    assert.deepEqual(await filaCampo(e).listar(), [], `momento ${momento}: fila`);
    const depois = situacoes.slice(situacoes.indexOf("em_rota"));
    assert.ok(depois.every((s) => s === "em_rota"), `momento ${momento}: voltou de em_rota (${situacoes.join(",")})`);
  }
});

test("o que entra na fila durante a rodada sobe com o enviador de quem chamou por último", async () => {
  const e = novoDono();
  const primeiro = adiada();
  const enviados = [];
  const item = (n) => ({ tipo: "x", metodo: "POST", caminho: `/x/${n}` });
  await filaCampo(e).enfileirar(item(1));
  const a = filaCampo(e).processar(async (i) => (enviados.push(`a${i.caminho}`), await primeiro.espera, { ok: true }));
  while (!enviados.length) await volta();
  await filaCampo(e).enfileirar(item(2));
  const b = filaCampo(e).processar(async (i) => (enviados.push(`b${i.caminho}`), { ok: true }));
  primeiro.solta();
  assert.deepEqual(await b, { enviados: 2, parou: null, revisao: 0 });
  await a;
  assert.deepEqual(enviados, ["a/x/1", "b/x/2"]);
});

test("sincronização em andamento não passa por cima do que mudou no aparelho; a carga montada para outro fica", async () => {
  const e = novoDono();
  const OUTRA = ID.replace("01a2", "02b3");
  const NOVA = ID.replace("01a2", "03c4");
  const VELHA = ID.replace("01a2", "04d5");
  const detalhe = adiada();
  let pediu = false;
  globalThis.__api = {
    ler: async (c) => {
      if (c === "/entregas") return { items: [{ id: ID }] };
      if (c === `/entregas/${ID}`) {
        pediu = true;
        await detalhe.espera;
        return carga("pronta");
      }
      return carga("separando", OUTRA);
    },
    enviar: async () => resposta(carga("em_rota")),
  };
  await guardarCarga(e, carga("concluida", VELHA)); // o servidor não lista mais: sai
  await guardarCarga(e, { ...carga("separando", OUTRA), montada_aqui: true });
  await guardarCarga(e, carga("pronta"));
  const sync = sincronizarEntregas(e);
  while (!pediu) await volta();
  // enquanto baixa: sai para a rota (sobe na hora, a fila fica vazia) e monta outra carga
  await registrar(e, ID, { tipo: "sair" });
  await filaCampo(e).processar(enviarEntrega(e));
  await guardarCarga(e, { ...carga("separando", NOVA), montada_aqui: true });
  detalhe.solta();
  await sync;
  const locais = await cargasLocais(e);
  assert.deepEqual(Object.fromEntries(locais.map((c) => [c.id, c.status])), { [ID]: "em_rota", [OUTRA]: "separando", [NOVA]: "separando" });
  assert.equal(locais.find((c) => c.id === OUTRA).montada_aqui, true);
});
