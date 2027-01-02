import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Page } from "@playwright/test";
import { contextoDoPerfil } from "./helpers/perfil";
import { emailsUnicos, cadastrarEmpresa, apiLogada, SENHA, entrar } from "./helpers/empresa";
import { cortinaSaiu, pedirNoTopo } from "./helpers/troca-loja";
import { cartaoRascunho, guardado } from "./helpers/pedido-passos";
import { TEMPO } from "./helpers/tempos";

// CEL-19: o aparelho de quem usava o Modo vendedor guarda pedidos e cadastros ainda não enviados. Depois da retirada do modo antigo
// os endereços `/campo/*` e o banco `nitrous-campo` continuam os mesmos: o que está guardado no formato da versão em produção sobe
// uma vez só, na empresa, na loja e na pessoa de quem o salvou. O teste escreve os registros direto no IndexedDB, sem usar o app.

const run = Date.now().toString(36);

type Registro = { loja: "rascunhos" | "fila"; chave: string; valor: unknown };

/** Grava no banco do campo (versão 3, a mesma em produção) sem passar pelo app. */
const semear = (page: Page, registros: Registro[]) =>
  page.evaluate(
    (lista) =>
      new Promise<void>((ok, falha) => {
        const o = indexedDB.open("nitrous-campo", 3);
        o.onupgradeneeded = () => {
          for (const n of ["rascunhos", "catalogo", "clientes", "formas_pagamento", "fila", "meta"]) if (!o.result.objectStoreNames.contains(n)) o.result.createObjectStore(n);
        };
        o.onerror = () => falha(o.error);
        o.onsuccess = () => {
          const db = o.result;
          const t = db.transaction(["rascunhos", "fila"], "readwrite");
          for (const r of lista) t.objectStore(r.loja).put(r.valor, r.chave);
          t.oncomplete = () => (db.close(), ok());
          t.onerror = () => falha(t.error);
        };
      }),
    registros,
  );

test("pedidos e cadastros guardados pela versão anterior sobem uma vez, na loja e na pessoa certas", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const emails = emailsUnicos("cel19", info);
  const ctx: BrowserContext = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  const api: APIRequestContext = await playwrightRequest.newContext({ baseURL: info.project.use.baseURL });
  await cadastrarEmpresa(page, `Fila antiga ${run} ${info.project.name}`, emails("admin"), { nome: "Admin Fila Antiga" });
  const sessao = await apiLogada(api, emails("admin"), { verificarGet: true });

  const lojaA = (await sessao.get("/lojas"))[0].id as string;
  const lojaB = (await sessao.post("/lojas", { nome: "Filial Centro", cnpj: "11222333000181" })).id as string;
  const tabela = ((await sessao.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const produto = (await sessao.post("/produtos", { nome: `Sal Antigo ${run}`, custo: "3,00", precos: [{ tabela_id: tabela, valor: "5,00" }], lojas: [{ loja_id: lojaA, atual: "500" }, { loja_id: lojaB, atual: "500" }] })).id as string;
  const clientes: Record<string, string> = {};
  for (const n of ["Rascunho", "Filial", "Outra Pessoa"]) clientes[n] = (await sessao.post("/clientes", { tipo_pessoa: "PF", nome: `Cliente ${n} ${run}` })).id;
  const forma = ((await sessao.get("/formas-pagamento")) as { id: string; nome: string }[])[0]!;
  const grupo = ((await sessao.get("/grupos-acesso")) as { id: string; nome: string }[]).find((g) => g.nome === "Vendedor")!.id;
  const pessoas: Record<string, { mail: string; id: string }> = {};
  for (const [quem, nome] of [["ana", "Ana Antiga"], ["bruno", "Bruno Antigo"]] as const) {
    await sessao.post("/funcionarios", { nome, email: emails(quem), lojas: [lojaA, lojaB], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
    const s = await apiLogada(api, emails(quem));
    pessoas[quem] = { mail: emails(quem), id: ((await s.get("/auth/me")) as { user_id: string }).user_id };
  }

  // data-real: o aparelho acabou de salvar; rascunho pronto com mais de 30 dias é apagado na abertura
  const agora = new Date().toISOString();
  const uuid = () => crypto.randomUUID();
  const ana = pessoas.ana!;
  const bruno = pessoas.bruno!;
  const linha = { item_id: produto, tipo: "produto", nome: `Sal Antigo ${run}`, codigo: "", unidade: "UN", variacao: "", variacoes: [], precos: [{ tabela_id: tabela, valor: "5.00" }], estoque: "500", detalhes: "", quantidade: "3", tabela_id: tabela, valor_unit: "5,00", desconto: "", desconto_tipo: "valor" };
  const pagamento = { confirmado: true, forma_id: forma.id, forma_nome: forma.nome, quando: "avista", base: "2026-01-05", n: 1, intervalo: 30, entrada: false };
  const rascunho = (dono: string, loja: string, cliente: { id: string; nome: string; provisorio?: boolean }, estado: "pronto" | "na_fila") => ({
    id: uuid(), user_id: dono, loja_id: loja, criado_em: agora, mexido_em: agora, estado, linhas: [linha], cliente, pagamento, ...(estado === "na_fila" ? { confirmado_em: agora } : {}),
  });
  let seq = 1_000;
  const item = (dono: string, loja: string, tipo: "pedido" | "cliente", caminho: string, corpo: unknown, chave: string): Registro => {
    const id = uuid();
    return { loja: "fila", chave: `${dono}:${loja}\u0001${id}`, valor: { id, seq: seq++, tipo, metodo: "POST", caminho, corpo, idempotency_key: chave, criado_em: agora, tentativas: 0, proxima_em: 0, estado: "pendente" } };
  };
  const salvo = (r: ReturnType<typeof rascunho>): Registro => ({ loja: "rascunhos", chave: `rasc:${r.user_id}:${r.loja_id}:${r.id}`, valor: r });
  const naFila = (r: ReturnType<typeof rascunho>) => [salvo(r), item(r.user_id, r.loja_id, "pedido", "/orcamentos", { rascunho_id: r.id }, r.id)];

  // cliente cadastrado sem sinal, com o pedido dele atrás na fila
  const chaveCliente = uuid();
  const provisorio = { id: `tmp-${chaveCliente}`, nome: `Cliente Novo ${run}`, provisorio: true };
  const doNovo = rascunho(ana.id, lojaA, provisorio, "na_fila");
  const pronto = rascunho(ana.id, lojaA, { id: clientes.Rascunho!, nome: `Cliente Rascunho ${run}` }, "pronto");
  const daFilial = rascunho(ana.id, lojaB, { id: clientes.Filial!, nome: `Cliente Filial ${run}` }, "na_fila");
  const doBruno = rascunho(bruno.id, lojaA, { id: clientes["Outra Pessoa"]!, nome: `Cliente Outra Pessoa ${run}` }, "na_fila");
  const registros: Registro[] = [
    item(ana.id, lojaA, "cliente", "/campo/clientes", { temp_id: provisorio.id, input: { tipo_pessoa: "PF", nome: provisorio.nome } }, chaveCliente),
    ...naFila(doNovo),
    salvo(pronto),
    ...naFila(daFilial),
    ...naFila(doBruno),
  ];

  // a lista é da loja: o orçamento só aparece na loja em que foi salvo
  const orcamentos = async (clienteId: string, loja = lojaA) => ((await sessao.get(`/orcamentos?cliente_id=${clienteId}&loja_id=${loja}&per_page=50`)) as { items: unknown[] }).items;
  const novos = async () => ((await sessao.get(`/clientes?q=${encodeURIComponent(provisorio.nome)}&per_page=50`)) as { items: { id: string }[] }).items;

  await ctx.clearCookies();
  await page.goto("/login");
  await semear(page, registros);
  await entrar(page, ana.mail, { aguardarSaida: true });
  await page.goto("/campo/rascunhos");

  // a fila da loja atual sobe sozinha: o cadastro primeiro, o pedido depois, uma vez cada
  await expect.poll(async () => (await novos()).length, { timeout: 30_000 }).toBe(1);
  const idNovo = (await novos())[0]!.id;
  await expect.poll(async () => (await orcamentos(idNovo)).length, { timeout: 30_000 }).toBe(1);
  // o resultado do que subiu abre sozinho por cima da lista: fecha antes de seguir
  const resultado = page.getByRole("dialog");
  await expect(resultado).toBeVisible({ timeout: 30_000 });
  await page.keyboard.press("Escape");
  await expect(resultado).toHaveCount(0);
  // o rascunho salvo continua na tela e é enviado por quem o salvou
  await cartaoRascunho(page, `Cliente Rascunho ${run}`).getByTestId("campo-rascunho-enviar").click();
  await expect.poll(async () => (await orcamentos(clientes.Rascunho!)).length, { timeout: 30_000 }).toBe(1);
  // o da outra loja e o da outra pessoa esperam
  expect(await orcamentos(clientes.Filial!, lojaB)).toHaveLength(0);
  expect(await orcamentos(clientes["Outra Pessoa"]!)).toHaveLength(0);

  // na outra loja, o pedido dela sobe
  await page.goto("/cadastros/clientes");
  await pedirNoTopo(page, "Filial Centro");
  await cortinaSaiu(page, "Filial Centro");
  await page.goto("/campo/rascunhos");
  await expect.poll(async () => (await orcamentos(clientes.Filial!, lojaB)).length, { timeout: 30_000 }).toBe(1);
  expect(await orcamentos(clientes["Outra Pessoa"]!)).toHaveLength(0);

  // recarregar não repete nada
  await page.reload();
  await expect.poll(async () => (await guardado(page, "fila")).length, { timeout: 30_000 }).toBe(1); // só o da outra pessoa
  for (const id of [idNovo, clientes.Rascunho!]) expect(await orcamentos(id)).toHaveLength(1);
  expect(await orcamentos(clientes.Filial!, lojaB)).toHaveLength(1);
  expect(await orcamentos(clientes.Filial!)).toHaveLength(0);
  expect(await novos()).toHaveLength(1);

  await ctx.close();
  await api.dispose();
});
