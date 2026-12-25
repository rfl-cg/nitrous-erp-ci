import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailsUnicos, SENHA } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { assentar } from "./helpers/esperas";

// O total do pedido na barra do Modo vendedor aparece inteiro, de mil reais a mais de um milhão: cortado, ele era lido como outro valor.
test("o total grande do pedido aparece inteiro na barra", async ({ browser }, info) => {
  const email = emailsUnicos("barratotal", info)("admin");
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  await cadastrarEmpresa(page, `Barra ${Date.now().toString(36)} ${info.project.name}`, email, { nome: "Admin Barra" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
  const tabela = ((await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const p = await page.request.post("/v1/produtos", { headers: h, data: { nome: "Gerador Portátil Lume", custo: "10,00", precos: [{ tabela_id: tabela, valor: "1234.56" }], lojas: [{ loja_id: loja, atual: "200" }] } });
  expect(p.ok(), await p.text()).toBeTruthy();
  const usina = await page.request.post("/v1/produtos", { headers: h, data: { nome: "Usina Solar Lume", custo: "1000000,00", precos: [{ tabela_id: tabela, valor: "1234567.89" }], lojas: [{ loja_id: loja, atual: "2" }] } });
  expect(usina.ok(), await usina.text()).toBeTruthy();

  const barato = await page.request.post("/v1/produtos", { headers: h, data: { nome: "Cabo Curto Lume", custo: "10,00", precos: [{ tabela_id: tabela, valor: "99.90" }], lojas: [{ loja_id: loja, atual: "9" }] } });
  expect(barato.ok(), await barato.text()).toBeTruthy();
  await page.goto("/campo");
  const total = page.getByTestId("campo-barra-total");
  // quanto o texto do total passa da própria caixa (cortado) e da pílula (vazado), em px
  const sobra = () =>
    total.evaluate((b) => {
      const caixa = b.getBoundingClientRect();
      const pilula = b.closest(".cp-tp")!.getBoundingClientRect();
      return Math.max(b.scrollWidth - b.clientWidth, pilula.left - caixa.left, caixa.right - pilula.right);
    });
  // no celular confere também em 430 px (os aparelhos grandes, de 421 a 480, cortavam o total)
  const inteiroNaBarra = async (valor: string) => {
    expect(await sobra(), `R$ ${valor}`).toBeLessThanOrEqual(1);
    const janela = page.viewportSize()!;
    if (janela.width >= 500) return;
    await page.setViewportSize({ width: 430, height: janela.height });
    await expect.poll(sobra, { message: `R$ ${valor} em 430 px` }).toBeLessThanOrEqual(1);
    await page.setViewportSize(janela);
  };
  const medir = async (rotulo: string) => {
    if (page.viewportSize()!.width !== 390) return;
    const antes = page.viewportSize()!;
    for (const largura of [390, 421, 430, 440, 480, 481]) {
      await page.setViewportSize({ width: largura, height: 844 });
      await assentar(page);
      const m = await total.evaluate((b) => {
        const barra = b.closest(".cp-fbar")!;
        const tp = b.closest(".cp-tp")!;
        return { texto: b.textContent, fonte: getComputedStyle(b).fontSize, corta: Math.max(b.scrollWidth - b.clientWidth, b.getBoundingClientRect().right - tp.getBoundingClientRect().right), itens: [...barra.children].map((c) => Math.round(c.getBoundingClientRect().x) + "+" + Math.round(c.getBoundingClientRect().width)).join(" "), altura: Math.round(barra.getBoundingClientRect().height) };
      });
      console.log(`MED|${rotulo}|${largura}|${JSON.stringify(m)}|FIM`);
      if (largura === 430) {
        const png = (await page.screenshot({ scale: "css" })).toString("base64");
        for (let i = 0; i * 8000 < png.length; i++) console.log(`CAP|15-total${rotulo}-430-claro|${i}|${png.slice(i * 8000, (i + 1) * 8000)}|FIM`);
      }
    }
    await page.setViewportSize(antes);
  };
  await page.getByRole("button", { name: "Adicionar Cabo Curto Lume" }).click();
  await expect(total).toContainText("99,90");
  await medir("a");
  await page.getByRole("button", { name: "Menos Cabo Curto Lume" }).first().click();
  const mais = page.getByRole("button", { name: "Mais Gerador Portátil Lume" }).first(); // no tablet de duas colunas o painel do pedido repete o botão
  await page.getByRole("button", { name: "Adicionar Gerador Portátil Lume" }).click();
  let unidades = 1;
  for (const [alvo, valor] of [[1, "1.234,56"], [10, "12.345,60"], [100, "123.456,00"]] as const) {
    for (; unidades < alvo; unidades++) await mais.click();
    await expect(total).toContainText(valor);
    await inteiroNaBarra(valor);
    if (alvo === 100) await medir("b");
  }
  await page.getByRole("button", { name: "Adicionar Usina Solar Lume" }).first().click();
  await expect(total).toContainText("1.358.023,89");
  await inteiroNaBarra("1.358.023,89");
  await medir("c");
  await ctx.close();
});
