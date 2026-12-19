import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";

// PERM-06: a coluna «Alcance» (escopo de registro) do editor de grupos. Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga
// todos): em qualquer aparelho o alcance se escolhe tocando num botão, sem passar o mouse, e o botão tem 44 px quando o aparelho é de toque.

type RegraApi = { dominio: string; operacao: string; nivel: string };
type DominioApi = { dominio: string; niveis: string[]; operacoes: { operacao: string; padrao: string }[] };

const DOMINIOS = ["clientes", "orcamentos", "vendas", "devolucoes", "receber", "comissoes", "metas", "agenda", "entregas", "visitas", "prospeccao", "carteira_crm", "compras", "cotacoes"];

test("grupos: alcance dos registros pela tela e pela API", async ({ page, request }, info) => {
  const { email, get, post, resposta } = await empresaPorApi(request, { prefixo: "alcance", empresa: "Alcance E2E", nome: "Operador Alcance", base }, info);

  // o catálogo traz os 14 domínios do §9.1, com os níveis e o padrão de hoje; comissões, metas, agenda, entregas, visitas e CRM vão até «loja»
  const catalogo = (await get("/acesso/escopos")) as DominioApi[];
  expect(catalogo.map((d) => d.dominio)).toEqual(DOMINIOS);
  const por = (d: string) => catalogo.find((x) => x.dominio === d)!;
  expect(por("clientes").niveis).toEqual(["proprio", "equipe", "loja", "empresa"]);
  for (const d of ["comissoes", "metas", "agenda", "entregas", "visitas", "carteira_crm"]) expect(por(d).niveis, d).toEqual(["proprio", "equipe", "loja"]);
  expect(por("comissoes").operacoes[0].padrao).toBe("proprio"); // sem vendas.comissoes.todos, só a própria comissão (regra de hoje)
  expect(por("entregas").operacoes.map((o) => o.operacao)).toEqual(["ver", "editar"]);

  const grupo = (await post("/grupos-acesso", { nome: "Vendedor alcance", permissoes: ["cadastros.clientes.ver"] })) as { id: string };
  const regras = async () => ((await get(`/grupos-acesso/${grupo.id}/escopos`)) as { regras: RegraApi[] }).regras;
  expect(await regras()).toEqual([]);

  await entrar(page, email, { exato: true, titulo: "Operador" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("row").filter({ hasText: "Vendedor alcance" }).or(page.locator(".lista-cartoes article").filter({ hasText: "Vendedor alcance" })).getByRole("button", { name: "Editar" }).click();
  const modal = page.getByRole("dialog");
  const alcance = modal.getByTestId("grupo-alcance");
  await alcance.scrollIntoViewIfNeeded();
  await expect(alcance.getByRole("heading", { name: "Alcance dos registros" })).toBeVisible();
  for (const d of DOMINIOS) await expect(alcance.getByTestId(`alcance-linha-${d}`)).toBeVisible();
  // tudo começa no padrão
  await expect(alcance.getByTestId("alcance-clientes-ver-padrao")).toHaveAttribute("aria-pressed", "true");
  // domínios que só vão até «loja» não oferecem «Todos»
  await expect(alcance.getByTestId("alcance-comissoes-ver-empresa")).toHaveCount(0);
  await expect(alcance.getByTestId("alcance-clientes-ver-empresa")).toHaveCount(1);

  // em aparelho de toque o botão tem 44 px (regra 12)
  const toque = await page.evaluate(() => window.matchMedia("(pointer: coarse)").matches);
  const caixa = await alcance.getByTestId("alcance-clientes-ver-proprio").boundingBox();
  if (toque) conferirAlturaDeToque(caixa!.height);

  // escolher: clientes «Meus» para ver e «Loja» para editar, comissões «Equipe», entregas operar «Loja»
  await alcance.getByTestId("alcance-clientes-ver-proprio").click();
  await alcance.getByTestId("alcance-clientes-editar-loja").click();
  await alcance.getByTestId("alcance-comissoes-ver-equipe").click();
  await alcance.getByTestId("alcance-entregas-editar-loja").click();
  await expect(alcance.getByTestId("alcance-clientes-ver-proprio")).toHaveAttribute("aria-pressed", "true");
  await expect(alcance.getByTestId("alcance-clientes-ver-padrao")).toHaveAttribute("aria-pressed", "false");
  expect(await modal.evaluate((el) => el.querySelector(".modal-body")!.scrollWidth <= el.querySelector(".modal-body")!.clientWidth)).toBe(true);

  const salvo = page.waitForResponse((r) => new RegExp(`/v1/grupos-acesso/${grupo.id}/escopos$`).test(r.url()) && r.request().method() === "PUT");
  await modal.getByRole("button", { name: "Salvar grupo" }).click();
  expect((await salvo).status()).toBe(200);
  await expect(modal).toBeHidden();
  const gravadas = await regras();
  expect(gravadas).toContainEqual({ dominio: "clientes", operacao: "ver", nivel: "proprio" });
  expect(gravadas).toContainEqual({ dominio: "clientes", operacao: "editar", nivel: "loja" });
  expect(gravadas).toContainEqual({ dominio: "comissoes", operacao: "ver", nivel: "equipe" });
  expect(gravadas).toContainEqual({ dominio: "entregas", operacao: "editar", nivel: "loja" });
  expect(gravadas).toHaveLength(4);

  // reabrir mostra o que foi gravado; voltar ao «Padrão» tira a regra
  await page.getByRole("row").filter({ hasText: "Vendedor alcance" }).or(page.locator(".lista-cartoes article").filter({ hasText: "Vendedor alcance" })).getByRole("button", { name: "Editar" }).click();
  await expect(alcance.getByTestId("alcance-clientes-ver-proprio")).toHaveAttribute("aria-pressed", "true");
  await expect(alcance.getByTestId("alcance-entregas-editar-loja")).toHaveAttribute("aria-pressed", "true");
  await alcance.getByTestId("alcance-clientes-ver-padrao").click();
  await alcance.getByTestId("alcance-clientes-editar-padrao").click();
  const salvo2 = page.waitForResponse((r) => new RegExp(`/v1/grupos-acesso/${grupo.id}/escopos$`).test(r.url()) && r.request().method() === "PUT");
  await modal.getByRole("button", { name: "Salvar grupo" }).click();
  expect((await salvo2).status()).toBe(200);
  await expect(modal).toBeHidden();
  expect((await regras()).map((r) => r.dominio).sort()).toEqual(["comissoes", "entregas"]);
  await semRolagemLateral(page);

  // a API recusa o que o catálogo não oferece: «Todos» em comissões, domínio desconhecido, operação que o domínio não tem
  for (const regra of [
    { dominio: "comissoes", operacao: "ver", nivel: "empresa" },
    { dominio: "inexistente", operacao: "ver", nivel: "loja" },
    { dominio: "comissoes", operacao: "editar", nivel: "loja" },
  ]) {
    const r = await resposta("PUT", `/grupos-acesso/${grupo.id}/escopos`, { regras: [regra] });
    expect(r.status(), JSON.stringify(regra)).toBe(422);
  }
  // o grupo de acesso total não tem escopo para configurar
  const grupos = (await get("/grupos-acesso")) as { id: string; sistema: boolean }[];
  const sistema = grupos.find((g) => g.sistema)!;
  expect((await resposta("GET", `/grupos-acesso/${sistema.id}/escopos`)).status()).toBe(409);
});
