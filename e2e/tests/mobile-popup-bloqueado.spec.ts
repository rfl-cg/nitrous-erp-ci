import { expect, test } from "@playwright/test";
import { DIA_FISCAL } from "./datas";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { prepararCargaIdempotente } from "./helpers/entregas";
import { avisoDeErro } from "./helpers/aviso";
import { TEMPO } from "./helpers/tempos";
import { abrirEnvio } from "./helpers/pedido-celular";

// DUP-169: com o pop-up bloqueado, «Imprimir (A4)» do pedido avisa e fica na tela (não troca a página pela URL).
// UX-40: o mesmo para a «Lista de separação» e a «Térmica 80 mm» da carga em Entregas.
// Vale no computador e em todos os perfis de toque; sem amarrar ao nome do perfil.

const run = Date.now().toString(36);

test("pop-up bloqueado: Imprimir (A4) do pedido avisa e continua na mesma tela", async ({ page }, info) => {
  // 6 projetos dividem o mesmo banco: e-mail único por perfil.
  const email = `popup.${run}.${info.project.name}@nitrous.test`;
  await cadastrarEmpresa(page, `Popup ${run} ${info.project.name}`, email);
  const api = await apiLogada(page.request, email);
  const lojas = await api.get("/lojas");
  const servico = await api.post("/servicos", { nome: "Serviço popup", custo: "20", valor_venda: "100,00", lojas: [{ loja_id: lojas[0].id }] });
  const cliente = await api.post("/clientes", { nome: "Cliente Popup", tipo_pessoa: "PF" });
  const venda = await api.post("/vendas", { cliente_id: cliente.id, data: DIA_FISCAL, itens: [{ item_id: servico.id, quantidade: "1" }] });

  await page.goto(`/vendas/${venda.id}`);
  await abrirEnvio(page, info);
  // O navegador bloqueia a janela: window.open devolve null.
  await page.evaluate(() => { (window as unknown as { __abertas: number }).__abertas = 0; window.open = () => { (window as unknown as { __abertas: number }).__abertas++; return null; }; });
  const antes = page.url();
  await page.getByRole("button", { name: "Imprimir (A4)" }).click();

  await expect(avisoDeErro(page, "O navegador bloqueou a janela. Libere os pop-ups deste site e tente novamente.")).toBeVisible();
  expect(await page.evaluate(() => (window as unknown as { __abertas: number }).__abertas)).toBe(1);
  expect(page.url()).toBe(antes);
});

test("pop-up bloqueado: Lista de separação e Térmica da carga avisam e continuam em Entregas", async ({ page }) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { post, entregador, vendas } = await prepararCargaIdempotente(page, "popup");
  await post("/entregas", { entregador_id: entregador, paradas: [{ pedido_id: vendas[0] }] });

  await page.goto("/vendas/entregas");
  await page.getByTestId("entrega-linha").first().click();
  await page.getByTestId("entrega-lista-separacao").waitFor();
  // O navegador bloqueia a janela: window.open devolve null.
  await page.evaluate(() => { (window as unknown as { __abertas: number }).__abertas = 0; window.open = () => { (window as unknown as { __abertas: number }).__abertas++; return null; }; });
  const antes = page.url();
  const aviso = avisoDeErro(page, "O navegador bloqueou a janela. Libere os pop-ups deste site e tente novamente.");
  for (const [i, id] of ["entrega-lista-separacao", "entrega-lista-termica"].entries()) {
    await page.getByTestId(id).click();
    await expect(aviso.first()).toBeVisible();
    expect(await page.evaluate(() => (window as unknown as { __abertas: number }).__abertas)).toBe(i + 1);
    expect(page.url()).toBe(antes);
    // o toast some antes do próximo clique: o segundo aviso não pode ser o primeiro ainda na tela
    await expect(aviso).toHaveCount(0);
  }
});
