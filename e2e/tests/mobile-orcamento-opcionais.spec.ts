import { test, expect } from "@playwright/test";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { emailUnico } from "./helpers/empresa";
import { criarPedidoPublico } from "./helpers/pedido-publico";
import { respostaProblema } from "./helpers/falhar-rota";

// ORC-03: itens opcionais do orçamento. O cliente marca no link público e o total recalcula; roda em todos os perfis de toque.
test("cliente marca o item opcional no link e o total recalcula", async ({ browser }, testInfo) => {
  const page = await browser.newPage();
  try {
    const { api, pedido } = await criarPedidoPublico(page.request, "Opcionais E2E", emailUnico("opcionais", testInfo), { opcional: true, valorPrincipal: "100.00", nomes: { cliente: "Cliente Opcional", produto: "Produto Fechado" } });
    expect(pedido.total).toBe("100.00");

    await page.goto(`/p/${pedido.token}`);
    const caixa = page.getByRole("checkbox", { name: /Opcional: incluir no pedido/ });
    await expect(caixa).toBeVisible();
    await expect(caixa).not.toBeChecked();
    // alvo de toque de 44 px (o rótulo inteiro é clicável)
    const alvo = await page.locator(".opc-escolha").boundingBox();
    conferirAlturaDeToque(alvo?.height ?? 0);
    await expect(page.locator(".tot .g")).toContainText("100,00");

    // a caixa só marca depois que o servidor confirma (controlada): check() conferiria o estado logo após o clique
    await caixa.click();
    await expect(caixa).toBeChecked();
    await expect(page.locator(".tot .g")).toContainText("140,00");
    await caixa.click();
    await expect(caixa).not.toBeChecked();
    await expect(page.locator(".tot .g")).toContainText("100,00");

    // sem rolagem lateral em nenhum tamanho
    await semRolagemLateral(page, { tolerancia: 1 });

    // marcado e recarregado: a escolha fica gravada
    // a caixa só marca depois que o servidor confirma (controlada): check() conferiria o estado logo após o clique
    await caixa.click();
    await expect(caixa).toBeChecked();
    await expect(page.locator(".tot .g")).toContainText("140,00");
    await page.reload();
    await expect(page.getByRole("checkbox", { name: /Opcional: incluir no pedido/ })).toBeChecked();
    const interno = await api.get(`/orcamentos/${pedido.id}`);
    expect(interno.total).toBe("140.00");
  } finally {
    await page.close();
  }
});

// ROB-11: a escolha vai sem o cookie da sessão e a recusa mostra o texto do status (410: link expirado).
test("escolha do opcional sai sem cookie e mostra o texto do link expirado (410)", async ({ browser }, testInfo) => {
  const page = await browser.newPage();
  try {
    const { pedido } = await criarPedidoPublico(page.request, "Opcionais 410 E2E", emailUnico("opcionais410", testInfo), { opcional: true, valorPrincipal: "100.00", nomes: { cliente: "Cliente Opcional 410", produto: "Produto Fechado" } });

    // um cookie de sessão no navegador do dono: a chamada pública não pode levá-lo
    await page.context().addCookies([{ name: "sessao_teste", value: "x", url: process.env.E2E_WEB_URL ?? testInfo.project.use.baseURL ?? "http://localhost:5173" }]);
    let cookieEnviado: string | undefined;
    let chamadas = 0;
    await page.route(`**/v1/publico/pedidos/${pedido.token}/opcionais`, async (route) => {
      chamadas++;
      cookieEnviado = (await route.request().allHeaders())["cookie"];
      await route.fulfill(respostaProblema(410, null, { type: null, detail: null }));
    });
    await page.goto(`/p/${pedido.token}`);
    await page.getByRole("checkbox", { name: /Opcional: incluir no pedido/ }).click(); // o servidor recusa (410): a caixa não marca
    await expect(page.getByText("Este link expirou. Solicite um novo link a quem enviou.")).toBeVisible();
    expect(chamadas).toBe(1); // o handler rodou: a ausência do cookie não passa por vazio
    expect(cookieEnviado).toBeUndefined();
  } finally {
    await page.close();
  }
});
