import { expect, test, type Page } from "@playwright/test";
import { usarServidorDeDesenvolvimento } from "./helpers/ambiente";

// LX-00a, camada local do Modo vendedor, testada no navegador (IndexedDB de verdade) importando os módulos do app pelo servidor de
// desenvolvimento: armazém versionado e por dono, apagar dados do aparelho, delta do catálogo, busca local e fila com idempotência e recuo.
// Não precisa de API nem de login. Só roda contra o Vite em modo dev (os módulos saem de /src/...); o build de produção é do lx00a-pwa.

// I-19: o E2E da CI roda no build de produção; este spec importa /src/..., então usa o Vite dev (E2E_DEV_URL) quando existir.
usarServidorDeDesenvolvimento(test);

test.describe("Modo vendedor: camada local (LX-00a)", () => {
  async function abrir(page: Page) {
    await page.goto("/login");
    await page.evaluate(
      () =>
        new Promise<void>((ok) => {
          const r = indexedDB.deleteDatabase("nitrous-campo");
          r.onsuccess = r.onerror = r.onblocked = () => ok();
        }),
    );
  }

  test("migração: o banco da versão 1 (só rascunhos) sobe para a atual sem perder o pedido em andamento", async ({ page }) => {
    await page.goto("/login");
    const r = await page.evaluate(async () => {
      await new Promise<void>((ok) => {
        const d = indexedDB.deleteDatabase("nitrous-campo");
        d.onsuccess = d.onerror = d.onblocked = () => ok();
      });
      await new Promise<void>((ok, erro) => {
        const o = indexedDB.open("nitrous-campo", 1);
        o.onupgradeneeded = () => o.result.createObjectStore("rascunhos");
        o.onsuccess = () => {
          const tx = o.result.transaction("rascunhos", "readwrite");
          tx.objectStore("rascunhos").put({ id: "r1", linhas: [1, 2] }, "u1:l1");
          tx.oncomplete = () => (o.result.close(), ok());
          tx.onerror = () => erro(tx.error);
        };
      });
      const m = await import("/src/lib/offline/armazem.ts");
      const rascunho = await m.lerLocal<{ id: string }>("u1:l1");
      const e = { user_id: "u1", loja_id: "l1" };
      await m.colecao("catalogo", e).gravar("a", { id: "a" });
      const lojas = await new Promise<string[]>((ok) => {
        const o = indexedDB.open("nitrous-campo");
        o.onsuccess = () => (ok([...o.result.objectStoreNames].sort()), o.result.close());
      });
      return { rascunho: rascunho?.id, versao: m.VERSAO_BANCO, lojas, catalogo: await m.colecao("catalogo", e).contar() };
    });
    expect(r.rascunho).toBe("r1");
    expect(r.versao).toBe(3); // a 3 (revisão de segurança) apaga o catálogo antigo, que podia ter custo
    expect(r.lojas).toEqual(["catalogo", "clientes", "fila", "formas_pagamento", "meta", "rascunhos"]);
    expect(r.catalogo).toBe(1);
  });

  test("coleções por usuário e loja: nada se mistura; aplicar é tudo ou nada e «substituir» esvazia o dono", async ({ page }) => {
    await abrir(page);
    const r = await page.evaluate(async () => {
      const m = await import("/src/lib/offline/armazem.ts");
      const a = m.colecao<{ n: number }>("clientes", { user_id: "u1", loja_id: "l1" });
      const b = m.colecao<{ n: number }>("clientes", { user_id: "u2", loja_id: "l1" });
      const c = m.colecao<{ n: number }>("clientes", { user_id: "u1", loja_id: "l2" });
      await a.aplicar([["x", { n: 1 }], ["y", { n: 2 }]]);
      await b.gravar("x", { n: 9 });
      await c.gravar("z", { n: 7 });
      const antes = { a: (await a.listar()).map((i) => i.n).sort(), b: (await b.listar()).map((i) => i.n), c: (await c.listar()).map((i) => i.n) };
      await a.aplicar([["w", { n: 3 }]], ["x"]);
      const meio = (await a.listar()).map((i) => i.n).sort();
      await a.aplicar([["k", { n: 5 }]], [], true);
      const fim = { a: (await a.listar()).map((i) => i.n), b: (await b.listar()).map((i) => i.n), um: await a.ler("k") };
      const mt = m.meta<string>("catalogo", { user_id: "u1", loja_id: "l1" });
      await mt.gravar("ok");
      return { antes, meio, fim, meta: await mt.ler() };
    });
    expect(r.antes).toEqual({ a: [1, 2], b: [9], c: [7] });
    expect(r.meio).toEqual([2, 3]);
    expect(r.fim).toEqual({ a: [5], b: [9], um: { n: 5 } });
    expect(r.meta).toBe("ok");
  });

  test("apagar dados do aparelho esvazia tudo (rascunho, catálogo, fila, meta) e o banco volta a funcionar", async ({ page }) => {
    await abrir(page);
    const r = await page.evaluate(async () => {
      const m = await import("/src/lib/offline/armazem.ts");
      const e = { user_id: "u1", loja_id: "l1" };
      await m.gravarLocal("u1:l1", { id: "r" });
      await m.colecao("catalogo", e).gravar("a", { id: "a" });
      await m.colecao("fila", e).gravar("f", { id: "f" });
      await m.meta("catalogo", e).gravar({ x: 1 });
      await m.metaGlobal("ultimo-me").gravar({ nome: "Vera" });
      let avisou = 0;
      m.quandoApagarDados(() => avisou++);
      await m.apagarDadosDoAparelho();
      const depois = {
        rascunho: (await m.lerLocal("u1:l1")) ?? null,
        catalogo: await m.colecao("catalogo", e).contar(),
        fila: await m.colecao("fila", e).contar(),
        meta: (await m.meta("catalogo", e).ler()) ?? null,
        me: (await m.metaGlobal("ultimo-me").ler()) ?? null,
      };
      // apagado: nada mais grava até o próximo login (`reabrirAparelho`, que o login chama)
      const sem = await m.colecao("catalogo", e).gravar("b", { id: "b" });
      m.reabrirAparelho();
      await m.colecao("catalogo", e).gravar("b", { id: "b" });
      return { depois, avisou, sem, volta: await m.colecao("catalogo", e).contar() };
    });
    expect(r.depois).toEqual({ rascunho: null, catalogo: 0, fila: 0, meta: null, me: null });
    expect(r.avisou).toBe(1);
    expect(r.sem).toBe(false);
    expect(r.volta).toBe(1);
  });

  test("sincronização do catálogo: primeira vez traz tudo, depois só o delta (com `desde`), aplica removidos e pagina", async ({ page }) => {
    await abrir(page);
    const r = await page.evaluate(async () => {
      const cat = await import("/src/lib/offline/catalogo.ts");
      const e = { user_id: "u1", loja_id: "l1" };
      const item = (id: string, nome: string) => ({ id, nome, codigo: id, codigo_barras: "", grupo_id: null, grupo_nome: "", estoque: "1", unidade: "un", precos: [], variacoes: [], tipo: "produto" }) as never;
      const chamadas: Array<Record<string, unknown>> = [];
      const base = { loja_id: "l1", visao_completa: false, grupos: [], page: 1, per_page: 500 };
      // 1ª rodada: sem `desde`, duas páginas (total 501 com 500 por página)
      const lote = Array.from({ length: 500 }, (_, i) => item(`i${i}`, `Item ${i}`));
      const r1 = await cat.sincronizarCatalogo(e, async (q) => {
        chamadas.push({ ...q });
        return { ...base, items: q.page === 1 ? lote : [item("ultimo", "Ultimo")], total: 501, removidos: [], sincronizado_em: "2026-11-19T08:00:00Z" } as never;
      });
      const total1 = await cat.itensLocais(e).contar();
      // 2ª rodada: delta com um novo, um alterado e um removido
      const r2 = await cat.sincronizarCatalogo(e, async (q) => {
        chamadas.push({ ...q });
        return { ...base, items: [item("novo", "Novo"), item("i0", "Item 0 alterado")], total: 2, removidos: ["i1", "ultimo"], sincronizado_em: "2026-11-19T09:00:00Z" } as never;
      });
      const alterado = (await cat.itensLocais(e).ler("i0")) as { nome: string };
      const meta = await cat.metaCatalogo(e).ler();
      return { chamadas, r1, total1, r2, total2: await cat.itensLocais(e).contar(), alterado: alterado.nome, novo: !!(await cat.itensLocais(e).ler("novo")), removido: !!(await cat.itensLocais(e).ler("i1")), meta: meta?.sincronizado_em };
    });
    expect(r.chamadas.map((c) => [c.page, c.desde ?? null])).toEqual([[1, null], [2, null], [1, "2026-11-19T08:00:00Z"]]);
    expect(r.total1).toBe(501);
    expect(r.r1).toMatchObject({ itens: 501, completo: true });
    expect(r.r2).toMatchObject({ itens: 2, removidos: 2, completo: false });
    expect(r.total2).toBe(500); // 501 + novo − i1 − ultimo
    expect(r.alterado).toBe("Item 0 alterado");
    expect(r.novo).toBe(true);
    expect(r.removido).toBe(false);
    expect(r.meta).toBe("2026-11-19T09:00:00Z");
  });

  test("busca local: todas as palavras, sem acento, por grupo e saldo; grupos com contagem e «sem grupo» por último", async ({ page }) => {
    await abrir(page);
    const r = await page.evaluate(async () => {
      const { filtrarCatalogo } = await import("/src/pages/campo/catalogo-local.ts");
      const i = (id: string, nome: string, grupo: string | null, estoque: string, codigo_barras = "") => ({ id, nome, codigo: `C-${id}`, codigo_barras, grupo_id: grupo ? `g-${grupo}` : null, grupo_nome: grupo ?? "", estoque }) as never;
      const todos = [i("1", "Sabão em pó Brisa", "Brisa", "5"), i("2", "Amaciante Brisa", "Brisa", "0"), i("3", "Esponja Lúmen", "Lume", "9", "7891234567895"), i("4", "Vassoura", null, "2")];
      const base = { loja_id: "l1", visao_completa: false, sincronizado_em: "x" };
      const ids = (c: object) => filtrarCatalogo(todos, c, base).items.map((x) => x.id);
      return {
        palavras: ids({ q: "brisa sabao" }),
        acento: ids({ q: "lumen" }),
        barras: ids({ q: "7891234567895" }),
        estoque: ids({ com_estoque: true }),
        grupo: ids({ grupo_id: "g-Brisa" }),
        sem: ids({ grupo_id: "sem" }),
        pagina: ids({ per_page: 2, page: 2 }),
        grupos: filtrarCatalogo(todos, { grupo_id: "g-Lume" }, base).grupos.map((g) => `${g.nome || "sem"}:${g.quantidade}`),
        total: filtrarCatalogo(todos, { per_page: 1 }, base).total,
      };
    });
    expect(r.palavras).toEqual(["1"]);
    expect(r.acento).toEqual(["3"]);
    expect(r.barras).toEqual(["3"]);
    expect(r.estoque).toEqual(["3", "1", "4"]); // por nome
    expect(r.grupo).toEqual(["2", "1"]); // por nome: Amaciante, Sabão
    expect(r.sem).toEqual(["4"]);
    expect(r.pagina).toEqual(["1", "4"]);
    expect(r.grupos).toEqual(["Brisa:2", "Lume:1", "Sem grupo:1"]); // o servidor e a camada local chamam os itens sem grupo de «Sem grupo» (UX/ROB 12/2026); o filtro de grupo não muda a contagem dos grupos
    expect(r.total).toBe(4);
  });

  test("fila: ordem, chave de idempotência estável, recuo exponencial na rede, 4xx vai para revisão e nunca some", async ({ page }) => {
    await abrir(page);
    const r = await page.evaluate(async () => {
      const f = await import("/src/lib/offline/fila.ts");
      const e = { user_id: "u1", loja_id: "l1" };
      const fila = f.filaCampo(e);
      const a = await fila.enfileirar({ tipo: "teste", metodo: "POST", caminho: "/a", corpo: { n: 1 } });
      const b = await fila.enfileirar({ tipo: "teste", metodo: "POST", caminho: "/b", corpo: { n: 2 } });
      const c = await fila.enfileirar({ tipo: "teste", metodo: "POST", caminho: "/c", corpo: { n: 3 } });
      const chaves = [a, b, c].map((i) => i.idempotency_key);
      const vistos: string[] = [];
      let agora = 1_000_000;
      // rodada 1: «a» sobe; «b» cai na rede → para (c nem é tentado) e fica com espera
      const r1 = await fila.processar(async (i) => (vistos.push(i.caminho), i.caminho === "/b" ? { ok: false, rede: true } : { ok: true }), () => agora);
      const depois1 = await fila.listar();
      // ainda na espera: nem tenta
      const r2 = await fila.processar(async (i) => (vistos.push("espera:" + i.caminho), { ok: true }), () => agora);
      // passou o recuo: «b» é recusado (422) e vai para revisão; «c» sobe
      agora += 60_000;
      const r3 = await fila.processar(async (i) => (vistos.push(i.caminho), i.caminho === "/b" ? { ok: false, rede: false, status: 422, mensagem: "Preço mudou" } : { ok: true }), () => agora);
      const resto = await fila.listar();
      await fila.reenviar(b.id);
      const reenviado = (await fila.listar())[0];
      return {
        chaves,
        unicas: new Set(chaves).size,
        r1, r2, r3, vistos,
        b1: { tentativas: depois1[0]!.tentativas, espera: depois1[0]!.proxima_em - 1_000_000, mesmaChave: depois1[0]!.idempotency_key === chaves[1] },
        resto: resto.map((i) => ({ c: i.caminho, estado: i.estado, erro: i.erro, mesmaChave: i.idempotency_key === chaves[1] })),
        reenviado: { estado: reenviado?.estado, tentativas: reenviado?.tentativas },
        atrasos: [1, 2, 3, 4, 9, 20].map((n) => f.atrasoDaTentativa(n, () => 0.5)),
        ordem: [a.seq < b.seq, b.seq < c.seq],
      };
    });
    expect(r.unicas).toBe(3);
    expect(r.ordem).toEqual([true, true]);
    expect(r.r1).toEqual({ enviados: 1, parou: "rede", revisao: 0 });
    expect(r.b1.tentativas).toBe(1);
    expect(r.b1.espera).toBeGreaterThanOrEqual(1_600);
    expect(r.b1.espera).toBeLessThanOrEqual(2_400);
    expect(r.b1.mesmaChave).toBe(true);
    expect(r.r2).toEqual({ enviados: 0, parou: "espera", revisao: 0 });
    expect(r.r3).toEqual({ enviados: 1, parou: null, revisao: 1 });
    expect(r.vistos).toEqual(["/a", "/b", "/b", "/c"]);
    expect(r.resto).toEqual([{ c: "/b", estado: "revisao", erro: "Preço mudou", mesmaChave: true }]);
    expect(r.reenviado).toEqual({ estado: "pendente", tentativas: 2 });
    expect(r.atrasos).toEqual([2_000, 4_000, 8_000, 16_000, 300_000, 300_000]);
  });
  // ---------- Revisão de segurança (privacidade do aparelho, vendas-campo.md §9) ----------

  test("o cache não guarda custo: a migração apaga o catálogo antigo e a sincronização tira o custo que vier", async ({ page }) => {
    await page.goto("/login");
    // um banco da versão 2 (como o de antes da correção), com catálogo que TEM custo e o «sincronizado_em» dele
    await page.evaluate(
      () =>
        new Promise<void>((ok, erro) => {
          const d = indexedDB.deleteDatabase("nitrous-campo");
          d.onsuccess = d.onerror = d.onblocked = () => {
            const o = indexedDB.open("nitrous-campo", 2);
            o.onupgradeneeded = () => {
              const db = o.result;
              db.createObjectStore("rascunhos");
              for (const n of ["catalogo", "clientes", "formas_pagamento", "fila", "meta"]) db.createObjectStore(n);
            };
            o.onsuccess = () => {
              const tx = o.result.transaction(["catalogo", "meta"], "readwrite");
              tx.objectStore("catalogo").put({ id: "a", nome: "A", custo: "12.00" }, "u1:l1\u0001a");
              tx.objectStore("meta").put({ sincronizado_em: "2026-11-01T00:00:00Z" }, "u1:l1\u0001catalogo");
              tx.objectStore("meta").put({ x: 1 }, "u1:l1\u0001clientes");
              tx.oncomplete = () => (o.result.close(), ok());
              tx.onerror = () => erro(tx.error);
            };
          };
        }),
    );
    const r = await page.evaluate(async () => {
      const m = await import("/src/lib/offline/armazem.ts");
      const cat = await import("/src/lib/offline/catalogo.ts");
      const e = { user_id: "u1", loja_id: "l1" };
      await m.lerLocal("x"); // abre o banco: a migração roda
      const depoisDaMigracao = { itens: await m.colecao("catalogo", e).contar(), metaCatalogo: (await cat.metaCatalogo(e).ler()) ?? null, metaClientes: (await m.meta("clientes", e).ler()) ?? null };
      // a resposta de um servidor antigo ainda traz custo: não pode ir para o IndexedDB
      const item = { id: "b", nome: "B", codigo: "b", codigo_barras: "", grupo_id: null, grupo_nome: "", estoque: "1", unidade: "un", precos: [], variacoes: [], tipo: "produto", custo: "9.90" } as never;
      await cat.sincronizarCatalogo(e, async () => ({ items: [item], total: 1, page: 1, per_page: 500, loja_id: "l1", visao_completa: true, filtrar_estoque: true, grupos: [], removidos: [], sincronizado_em: "2026-11-20T08:00:00Z", versao: 1, reiniciar: false, ate: "", proximo: "" }));
      const guardado = (await m.colecao("catalogo", e).ler("b")) as Record<string, unknown>;
      const emMemoria = (await cat.itensEmMemoria(e))[0] as Record<string, unknown>;
      return { depoisDaMigracao, custoGuardado: "custo" in guardado, custoEmMemoria: "custo" in emMemoria };
    });
    expect(r.depoisDaMigracao).toEqual({ itens: 0, metaCatalogo: null, metaClientes: { x: 1 } });
    expect(r.custoGuardado).toBe(false);
    expect(r.custoEmMemoria).toBe(false);
  });

  test("sincronização cortada no teto de páginas não registra o ponto de partida; permissão que mudou refaz o cache", async ({ page }) => {
    await abrir(page);
    const r = await page.evaluate(async () => {
      const cat = await import("/src/lib/offline/catalogo.ts");
      const e = { user_id: "u1", loja_id: "l1" };
      const item = (id: string) => ({ id, nome: id, codigo: id, codigo_barras: "", grupo_id: null, grupo_nome: "", estoque: "1", unidade: "un", precos: [], variacoes: [], tipo: "produto" }) as never;
      const resp = (items: unknown[], extra: object) => ({ items, total: 1, page: 1, per_page: 500, loja_id: "l1", visao_completa: false, grupos: [], removidos: [], sincronizado_em: "2026-11-20T08:00:00Z", versao: 1, reiniciar: false, ate: "2026-11-20T08:00:05Z", proximo: "", ...extra }) as never;
      // um servidor que nunca acaba (sempre devolve `proximo`)
      let n = 0;
      const cortada = await cat.sincronizarCatalogo(e, async () => resp([item(`p${n++}`)], { proximo: `2026-11-20T08:00:00Z|${n}` }));
      const meta1 = (await cat.metaCatalogo(e).ler()) ?? null;
      // rodada completa, como quem NÃO vê tudo
      await cat.sincronizarCatalogo(e, async () => resp([item("v1"), item("v2")], {}));
      const antes = await cat.itensLocais(e).contar();
      // a pessoa passou a ver tudo: o delta (só `desde`) não serve; o cache é refeito do zero, sem sobras
      const chamadas: Array<string | null> = [];
      await cat.sincronizarCatalogo(e, async (q) => (chamadas.push(q.desde ?? null), resp(q.desde ? [item("novo")] : [item("t1"), item("t2"), item("t3")], { visao_completa: true })));
      return { cortada, meta1, antes, chamadas, depois: (await cat.itensLocais(e).listar()).map((i) => (i as { id: string }).id).sort(), meta: (await cat.metaCatalogo(e).ler())?.visao_completa };
    });
    expect(r.cortada).toMatchObject({ completo: true, parcial: true });
    expect(r.cortada.itens).toBe(200);
    expect(r.meta1).toBeNull();
    expect(r.antes).toBe(2);
    expect(r.chamadas[0]).not.toBeNull();
    expect(r.chamadas).toHaveLength(2);
    expect(r.chamadas[1]).toBeNull();
    expect(r.depois).toEqual(["t1", "t2", "t3"]);
    expect(r.meta).toBe(true);
  });

  test("sair apaga tudo (com aviso do que não foi enviado); sessão que acaba ou outra pessoa entrando mantém só o que não foi enviado", async ({ page }) => {
    await abrir(page);
    const r = await page.evaluate(async () => {
      const m = await import("/src/lib/offline/armazem.ts");
      const saida = await import("/src/lib/offline/saida.ts");
      const e = { user_id: "u1", loja_id: "l1" };
      await m.gravarLocal("rasc:u1:l1:a", { id: "a", estado: "pronto", linhas: [{ item_id: "x" }] }); // não enviado
      await m.gravarLocal("rasc:u1:l1:b", { id: "b", estado: "enviado", linhas: [{ item_id: "x" }] }); // histórico
      await m.gravarLocal("u1:l1", { id: "c", estado: "rascunho", linhas: [] }); // carrinho vazio
      await m.gravarLocal("rasc:u1:l1:d", { id: "d", estado: "na_fila", linhas: [{ item_id: "x" }] }); // não enviado
      await m.colecao("fila", e).gravar("f1", { id: "f1", tipo: "pedido" });
      await m.colecao("fila", e).gravar("f2", { id: "f2", tipo: "cliente" });
      await m.colecao("catalogo", e).gravar("i1", { id: "i1" });
      await m.colecao("clientes", e).gravar("c1", { id: "c1" });
      await m.metaGlobal("ultimo-me").gravar({ user_id: "u1" });
      const contagem = await m.contarNaoEnviados();
      const aviso = await saida.avisoDeSaida();
      // a sessão acabou (401): apaga o que se baixa de novo e o «quem sou eu»; o que não subiu fica
      await m.apagarDadosDoAparelho({ manterNaoEnviados: true });
      const mantido = {
        a: !!(await m.lerLocal("rasc:u1:l1:a")),
        d: !!(await m.lerLocal("rasc:u1:l1:d")),
        b: !!(await m.lerLocal("rasc:u1:l1:b")),
        c: !!(await m.lerLocal("u1:l1")),
        fila: await m.colecao("fila", e).contar(),
        catalogo: await m.colecao("catalogo", e).contar(),
        clientes: await m.colecao("clientes", e).contar(),
        me: !!(await m.metaGlobal("ultimo-me").ler()),
      };
      // sair de verdade: tudo
      await m.apagarDadosDoAparelho();
      const vazio = { a: !!(await m.lerLocal("rasc:u1:l1:a")), fila: await m.colecao("fila", e).contar(), nada: await saida.avisoDeSaida() };
      return { contagem, aviso, mantido, vazio };
    });
    expect(r.contagem).toEqual({ pedidos: 2, clientes: 1 });
    expect(r.aviso).toContain("2 pedidos não enviados");
    expect(r.aviso).toContain("1 cadastro de cliente não enviado");
    expect(r.aviso).toContain("serão excluídos deste aparelho");
    expect(r.mantido).toEqual({ a: true, d: true, b: false, c: false, fila: 2, catalogo: 0, clientes: 0, me: false });
    expect(r.vazio).toEqual({ a: false, fila: 0, nada: null });
  });

  test("abrir sem sinal só vale para quem o servidor confirmou, nos últimos 14 dias; outra pessoa entrando troca os dados do aparelho", async ({ page }) => {
    await abrir(page);
    const r = await page.evaluate(async () => {
      const m = await import("/src/lib/offline/armazem.ts");
      const s = await import("/src/lib/session.ts");
      const eu = { user_id: "u1", nome: "Vera" } as never;
      const dia = 24 * 3600 * 1000;
      await m.metaGlobal("ultimo-me").gravar(eu);
      const semConfirmar = (await s.meDoAparelho()) ?? null; // «quem sou eu» sem a confirmação do servidor
      await s.gravarSessaoCampo(eu);
      const hoje = (await s.meDoAparelho()) as { nome?: string } | undefined;
      const em13 = (await s.meDoAparelho(Date.now() + 13 * dia)) as { nome?: string } | undefined;
      const em15 = (await s.meDoAparelho(Date.now() + 15 * dia)) ?? null;
      // a confirmação é de outra pessoa que o «quem sou eu»: não vale
      await s.sessaoCampo.gravar({ user_id: "outra", validado_em: new Date().toISOString() });
      const trocada = (await s.meDoAparelho()) ?? null;
      // a Vera tem catálogo e um pedido não enviado; entra o Caio no mesmo aparelho
      await s.gravarSessaoCampo(eu);
      const e = { user_id: "u1", loja_id: "l1" };
      await m.colecao("catalogo", e).gravar("i1", { id: "i1" });
      await m.gravarLocal("rasc:u1:l1:a", { id: "a", estado: "pronto", linhas: [{ item_id: "x" }] });
      await s.gravarSessaoCampo({ user_id: "u2", nome: "Caio" } as never);
      return { semConfirmar, hoje: hoje?.nome, em13: em13?.nome, em15, trocada, depoisCatalogo: await m.colecao("catalogo", e).contar(), pedidoDaVera: !!(await m.lerLocal("rasc:u1:l1:a")), agora: ((await s.meDoAparelho()) as { nome?: string } | undefined)?.nome };
    });
    expect(r.semConfirmar).toBeNull();
    expect(r.hoje).toBe("Vera");
    expect(r.em13).toBe("Vera");
    expect(r.em15).toBeNull();
    expect(r.trocada).toBeNull();
    expect(r.depoisCatalogo).toBe(0);
    expect(r.pedidoDaVera).toBe(true); // o que não foi enviado fica, no escopo dela
    expect(r.agora).toBe("Caio");
  });

  test("fila: o código do gerente não vai para o aparelho", async ({ page }) => {
    await abrir(page);
    const r = await page.evaluate(async () => {
      const f = await import("/src/pages/campo/fila-campo.ts");
      const fila = await import("/src/lib/offline/fila.ts");
      const m = await import("/src/lib/offline/armazem.ts");
      const e = { user_id: "u1", loja_id: "l1" };
      const rascunho = { id: "r1", user_id: "u1", loja_id: "l1", criado_em: "2026-11-20T08:00:00Z", mexido_em: "2026-11-20T08:00:00Z", estado: "pronto", linhas: [{ item_id: "x", nome: "X", quantidade: "1", valor_unit: "10.00", variacao: "" }], cliente: { id: "c1", nome: "Cliente" } } as never;
      await f.enfileirarPedido(e, rascunho, { vendedorId: "v1", codigoGerente: "segredo-1234" });
      const item = (await fila.filaCampo(e).listar())[0]!;
      const bruto = JSON.stringify(await m.colecao("fila", e).listar()) + JSON.stringify(await m.listarLocal(""));
      return { corpo: item.corpo, vazou: bruto.includes("segredo-1234") };
    });
    expect(r.corpo).toEqual({ rascunho_id: "r1", vendedor_id: "v1", precisa_codigo: true });
    expect(r.vazou).toBe(false);
  });

  test("entrar outra pessoa no aparelho tira o catálogo e a sessão do campo da anterior; o que ela não enviou fica no escopo dela", async ({ page }) => {
    await abrir(page);
    const r = await page.evaluate(async () => {
      const s = await import("/src/lib/session.ts");
      const m = await import("/src/lib/offline/armazem.ts");
      const a = { user_id: "u1", loja_id: "l1" };
      const preparar = async () => {
        await m.metaGlobal("ultimo-me").gravar({ user_id: "u1", nome: "Vera" });
        await m.metaGlobal("sessao-campo").gravar({ user_id: "u1", validado_em: new Date().toISOString() });
        await m.colecao("catalogo", a).gravar("x", { id: "x" });
      };
      await preparar();
      await m.gravarLocal("u1:l1", { id: "r", linhas: [1], estado: "rascunho" });
      await s.apagarSeOutraPessoa("u1"); // a mesma pessoa: nada sai
      const mesma = await m.colecao("catalogo", a).contar();
      await s.apagarSeOutraPessoa("u2"); // outra pessoa: sai o da Vera, fica o rascunho dela
      const outra = { catalogo: await m.colecao("catalogo", a).contar(), sessao: (await m.metaGlobal("sessao-campo").ler()) ?? null, me: (await m.metaGlobal("ultimo-me").ler()) ?? null, rascunho: (await m.lerLocal<{ id: string }>("u1:l1"))?.id };
      await preparar();
      await s.apagarSeOutraPessoa(undefined); // não deu para saber quem entrou: apaga por segurança
      const semQuem = await m.colecao("catalogo", a).contar();
      return { mesma, outra, semQuem };
    });
    expect(r.mesma).toBe(1);
    expect(r.outra).toEqual({ catalogo: 0, sessao: null, me: null, rascunho: "r" });
    expect(r.semQuem).toBe(0);
  });

  test("saiu no meio de um envio: a resposta que volta depois da limpeza não recria o banco nem grava o pedido; o motor para", async ({ page }) => {
    await abrir(page);
    const r = await page.evaluate(async () => {
      const f = await import("/src/lib/offline/fila.ts");
      const m = await import("/src/lib/offline/armazem.ts");
      const e = { user_id: "u1", loja_id: "l1" };
      await m.gravarLocal("u1:l1", { id: "r", linhas: [1], estado: "na_fila" });
      await f.filaCampo(e).enfileirar({ tipo: "teste", metodo: "POST", caminho: "/a", corpo: {} });
      await f.filaCampo(e).enfileirar({ tipo: "teste", metodo: "POST", caminho: "/b", corpo: {} });
      const enviados: string[] = [];
      let liberar!: () => void;
      const travado = new Promise<void>((ok) => (liberar = ok));
      let noAr!: () => void;
      const chegou = new Promise<void>((ok) => (noAr = ok));
      const rodada = f.filaCampo(e).processar(async (i) => {
        enviados.push(i.caminho);
        noAr();
        await travado; // o POST de «/a» está no ar
        return { ok: true };
      });
      await chegou;
      await m.apagarDadosDoAparelho(); // a pessoa sai agora, com o POST no ar
      liberar();
      await rodada;
      // a resposta de «/a» chega: o pedido seria marcado como enviado (e o catálogo, reaberto, gravado)
      await m.gravarLocal("u1:l1", { id: "r", linhas: [1], estado: "enviado" });
      const gravou = await m.colecao("catalogo", e).gravar("a", { id: "a" });
      const banco = (await indexedDB.databases()).some((b) => b.name === "nitrous-campo");
      const lido = (await m.lerLocal("u1:l1")) ?? null;
      // o próximo login libera o aparelho de novo
      m.reabrirAparelho();
      await m.colecao("catalogo", e).gravar("b", { id: "b" });
      return { enviados, gravou, banco, lido, volta: await m.colecao("catalogo", e).contar() };
    });
    expect(r.enviados).toEqual(["/a"]); // «/b» nem começa
    expect(r.gravou).toBe(false);
    expect(r.banco).toBe(false);
    expect(r.lido).toBeNull();
    expect(r.volta).toBe(1);
  });
});
