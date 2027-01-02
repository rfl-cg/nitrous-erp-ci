import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailsUnicos, SENHA } from "./helpers/empresa";
import { noCelular, rodapeDoPedido, totalDoPedido } from "./helpers/pedido-passos";
import { contextoDoPerfil } from "./helpers/perfil";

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

  await page.goto("/campo");
  const total = totalDoPedido(page); // no celular, o total do rodapé do pedido (CEL-05)
  // quanto o texto do total passa da própria caixa (cortado) e da pílula (vazado), em px
  const sobra = () =>
    total.evaluate((b) => {
      const caixa = b.getBoundingClientRect();
      const pilula = b.closest(".cp-tp, .cs-pedido, .cel-rodape")!.getBoundingClientRect(); // no celular, o rodapé do pedido (CEL-05)
      return Math.max(b.scrollWidth - b.clientWidth, pilula.left - caixa.left, caixa.right - pilula.right);
    });
  // no celular confere também em 430 px (os aparelhos grandes, de 421 a 480, cortavam o total)
  const inteiroNaBarra = async (valor: string) => {
    expect(await sobra(), `R$ ${valor}`).toBeLessThanOrEqual(1);
    // o rodapé do celular acomoda o total grande quebrando a ação para a linha de baixo, nunca para fora da tela
    if (noCelular(page)) expect(await rodapeDoPedido(page).evaluate((r) => r.scrollWidth - r.clientWidth), `R$ ${valor}`).toBeLessThanOrEqual(1);
    const janela = page.viewportSize()!;
    if (janela.width >= 500) return;
    await page.setViewportSize({ width: 430, height: janela.height });
    await expect.poll(sobra, { message: `R$ ${valor} em 430 px` }).toBeLessThanOrEqual(1);
    await page.setViewportSize(janela);
  };
  const mais = page.getByRole("button", { name: "Mais Gerador Portátil Lume" }).first(); // no tablet de duas colunas o painel do pedido repete o botão
  await page.getByRole("button", { name: "Adicionar Gerador Portátil Lume" }).click();
  let unidades = 1;
  for (const [alvo, valor] of [[1, "1.234,56"], [10, "12.345,60"], [100, "123.456,00"]] as const) {
    for (; unidades < alvo; unidades++) await mais.click();
    await expect(total).toContainText(valor);
    await inteiroNaBarra(valor);
  }
  await page.getByRole("button", { name: "Adicionar Usina Solar Lume" }).first().click();
  await expect(total).toContainText("1.358.023,89");
  await inteiroNaBarra("1.358.023,89");
  await ctx.close();
});
