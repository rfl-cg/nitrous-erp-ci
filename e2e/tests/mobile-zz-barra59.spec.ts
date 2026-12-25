// TEMPORÁRIO (não entra no repositório): mede o rótulo e o total do trilho do tablet e reprova de propósito para publicar as imagens.
import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailsUnicos, SENHA } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

test("trilho do tablet", async ({ browser }, info) => {
  test.setTimeout(TEMPO.outro(300_000));
  const email = emailsUnicos("barra59", info)("admin");
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  await cadastrarEmpresa(page, `Barra ${Date.now().toString(36)}`, email, { nome: "Admin Barra" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
  const tabela = ((await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const p = await page.request.post("/v1/produtos", { headers: h, data: { nome: "Gerador Portátil Lume", custo: "10,00", precos: [{ tabela_id: tabela, valor: "1234.56" }], lojas: [{ loja_id: loja, atual: "90" }] } });
  expect(p.ok(), await p.text()).toBeTruthy();

  const medidas: string[] = [];
  const foto = async (nome: string) => {
    await info.attach(nome, { body: await page.screenshot({ clip: { x: 0, y: 0, width: 260, height: 300 } }), contentType: "image/png" });
    medidas.push(`${nome}: ${await page.evaluate(() => [...document.querySelectorAll(".cp-fbar, .cp-tp, .cp-tp .cp-l b")].map((e) => { const r = e.getBoundingClientRect(); return `${e.className || e.tagName} ${r.left.toFixed(0)}..${r.right.toFixed(0)}`; }).join(" | "))}`);
  };
  const proposta = 'html[data-ui="tablet"] .cp-tp .cp-l { white-space: normal; text-align: center; }';
  await page.goto("/campo");
  await expect(page.getByTestId("campo-barra-pedido")).toContainText("Novo pedido");
  await foto("vazio-antes");
  const estilo = await page.addStyleTag({ content: proposta });
  await foto("vazio-depois");
  await estilo.evaluate((e) => (e as Element).remove());
  await page.getByRole("button", { name: "Adicionar Gerador Portátil Lume" }).click();
  await expect(page.getByTestId("campo-barra-itens")).toContainText("1 item");
  await foto("cheio-1mil");
  for (let i = 0; i < 9; i++) await page.getByRole("button", { name: "Mais Gerador Portátil Lume" }).click();
  await expect(page.getByTestId("campo-barra-itens")).toContainText("10 un");
  await foto("cheio-12mil");
  expect(medidas).toEqual([]);
});
