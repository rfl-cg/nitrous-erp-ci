// TEMPORÁRIO (não entra no repositório): mede o total do pedido na barra e reprova de propósito para publicar as imagens.
import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailsUnicos, SENHA } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

test("barra do pedido", async ({ browser }, info) => {
  test.setTimeout(TEMPO.outro(300_000));
  const email = emailsUnicos("barra59", info)("admin");
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  await cadastrarEmpresa(page, `Barra ${Date.now().toString(36)}`, email, { nome: "Admin Barra" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
  const tabela = ((await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const p = await page.request.post("/v1/produtos", { headers: h, data: { nome: "Gerador Portátil Lume", custo: "10,00", precos: [{ tabela_id: tabela, valor: "1234.56" }], lojas: [{ loja_id: loja, atual: "200" }] } });
  expect(p.ok(), await p.text()).toBeTruthy();

  const medidas: string[] = [];
  const foto = async (nome: string) => {
    const tablet = (await page.locator("html").getAttribute("data-ui")) === "tablet";
    const v = page.viewportSize()!;
    await info.attach(nome, { body: await page.screenshot({ clip: tablet ? { x: 0, y: 0, width: 260, height: 300 } : { x: 0, y: v.height - 110, width: v.width, height: 110 } }), contentType: "image/png" });
    medidas.push(`${nome}: ${await page.evaluate(() => [...document.querySelectorAll<HTMLElement>(".cp-tp, .cp-tp .cp-l, .cp-tp .cp-l span, .cp-tp .cp-l b")].map((e) => { const r = e.getBoundingClientRect(); return `${e.className || e.tagName} ${r.left.toFixed(0)}..${r.right.toFixed(0)} ${e.clientWidth}/${e.scrollWidth}`; }).join(" | "))}`);
  };
  await page.goto("/campo");
  await page.getByRole("button", { name: "Adicionar Gerador Portátil Lume" }).click();
  await expect(page.getByTestId("campo-barra-itens")).toContainText("1 item");
  await foto("um");
  for (let i = 0; i < 9; i++) await page.getByRole("button", { name: "Mais Gerador Portátil Lume" }).click();
  await expect(page.getByTestId("campo-barra-itens")).toContainText("10 un");
  await foto("dez");
  for (let i = 0; i < 90; i++) await page.getByRole("button", { name: "Mais Gerador Portátil Lume" }).click();
  await expect(page.getByTestId("campo-barra-itens")).toContainText("100 un");
  await foto("cem");
  expect(medidas).toEqual([]);
});
