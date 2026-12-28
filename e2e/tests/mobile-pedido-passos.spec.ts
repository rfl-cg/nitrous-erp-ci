import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, verificaLayout } from "./helpers/layout";
import { abrirDados, confirmarPagamento, continuar, escolherCliente, irAoPasso } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { escolherOpcaoToque } from "./helpers/campos";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// LX-20: pedido em passos (Cliente → Produtos → Pagamento → Salvar) com trava, em todos os aparelhos, inclusive no computador.
// Prévia: design/pedido-passos-preview.html. No toque o campo de cliente e o de itens abrem em folha; no computador são caixas de busca.

test("pedido em passos: trava, voltar, Ctrl S, salvar e editar abrindo no passo 4", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque } = perfil(info);
  const medida = { minimo: toque ? 44 : 0 };
  const email = emailUnico("lx20", info);
  await cadastrarEmpresa(page, "Passos LX20", email, { nome: "Admin LX20" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const cli = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PF", nome: "Cliente LX20" } });
  expect(cli.ok()).toBeTruthy();
  const lojas = await (await page.request.get("/v1/lojas", { headers })).json();
  const prod = await page.request.post("/v1/produtos", { headers, data: { nome: "Produto LX20", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "20" }] } });
  expect(prod.ok()).toBeTruthy();

  const continuarBtn = page.getByTestId("passo-continuar");
  const passo = (n: number) => page.getByTestId(`passo-${n}`);
  const adicionarItem = async () => {
    const nome = "Buscar produto por nome, código ou leitor";
    await escolherOpcaoToque(page, toque, nome, "Produto LX20", /Produto LX20/);
    await page.getByRole("textbox", { name: "Valor de Produto LX20", exact: true }).fill("30,00");
  };

  // ---- passo 1: a trava ----
  await page.goto("/vendas/novo?completo=1");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Nova venda");
  await expect(page.getByRole("list", { name: "Passos do pedido" }).getByRole("button")).toHaveCount(4);
  await expect(passo(1)).toHaveAttribute("aria-current", "step");
  for (const n of [2, 3, 4]) await expect(passo(n)).toHaveAttribute("data-estado", "travado");
  await expect(continuarBtn).toHaveAttribute("aria-disabled", "true");
  await expect(continuarBtn).toContainText("Selecione o cliente");
  if (toque) {
    // UI-06: o motivo do passo bloqueado quebra linha dentro do botão; não sai cortado pela borda (390 e 360 px)
    const largura = page.viewportSize()!.width;
    const caixa = (await continuarBtn.boundingBox())!;
    expect(caixa.x + caixa.width, "botão de continuar dentro da tela").toBeLessThanOrEqual(largura + 1);
    expect(await continuarBtn.evaluate((el) => el.scrollWidth <= el.clientWidth + 1), "rótulo do botão não é cortado").toBe(true);
    conferirAlturaDeToque(caixa.height, "alvo de toque do botão");
    // o botão da loja no cabeçalho também tem 44 px de alvo
    conferirAlturaDeToque((await page.getByTestId("loja-atual").boundingBox())!.height, "botão de filial");
  }
  await continuarBtn.click({ force: true }); // aria-disabled: o Playwright só clica com force
  await expect(passo(1)).toHaveAttribute("aria-current", "step"); // não avançou
  await passo(3).click({ force: true });
  await expect(passo(1)).toHaveAttribute("aria-current", "step");
  await expect(page.getByTestId("salvar-pedido")).toHaveCount(0);
  // os dados da venda estão no passo 1: recolhidos no toque, abertos no computador; nada saiu do formulário
  await abrirDados(page);
  for (const campo of ["Número", "Data", "Situação", "Vendedor", "Prazo de entrega", "Canal de venda", "Centro de custo", "Tipo da venda"]) await expect(page.getByLabel(campo, { exact: true })).toBeVisible();
  await verificaLayout(page, medida);
  // Ctrl S num pedido novo, sem cliente: fica no passo que falta, não salva
  await page.keyboard.press("Control+s");
  await expect(passo(1)).toHaveAttribute("aria-current", "step");
  await escolherCliente(page, "Cliente LX20");
  await expect(page.getByTestId("cliente-escolhido")).toContainText("Cliente LX20");
  await expect(passo(2)).toHaveAttribute("data-estado", "livre");
  await expect(passo(3)).toHaveAttribute("data-estado", "travado");
  await page.screenshot({ path: info.outputPath("passo-1.png") });
  if (!toque) {
    // janela estreita no modo computador: 2 colunas até 761 px; abaixo, a coluna única do formulário e a barra sem margem
    const colunas = () => page.locator(".form-layout.passos").evaluate((el) => getComputedStyle(el).gridTemplateColumns.split(" ").length);
    const larguraAntes = page.viewportSize()!;
    for (const [largura, esperado] of [[1024, 2], [900, 2], [700, 1]] as const) {
      await page.setViewportSize({ width: largura, height: larguraAntes.height });
      expect(await colunas(), `colunas a ${largura} px`).toBe(esperado);
      const largos = await page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.getBoundingClientRect().right > innerWidth + 1 && e.getBoundingClientRect().width > 0).slice(0, 6).map((e) => `${e.tagName}.${(e as HTMLElement).className} ${Math.round(e.getBoundingClientRect().right)} ${innerWidth} sw${document.documentElement.scrollWidth}`));
      expect(largos, `sem rolagem lateral a ${largura} px`).toEqual([]);
    }
    expect(await page.locator(".savebar").evaluate((el) => getComputedStyle(el).marginLeft)).toBe("0px");
    await page.setViewportSize(larguraAntes);
  }

  // ---- passo 2: itens e transporte ----
  await expect(continuarBtn).not.toHaveAttribute("aria-disabled", "true");
  await continuar(page);
  await expect(passo(2)).toHaveAttribute("aria-current", "step");
  await expect(passo(1)).toHaveAttribute("data-estado", "feito");
  await expect(continuarBtn).toContainText("Adicione ao menos um produto ou serviço");
  await expect(page.getByLabel("Valor do frete", { exact: true })).toBeVisible(); // Transporte fica no passo 2
  await adicionarItem();
  await page.getByLabel("Valor do frete", { exact: true }).fill("5");
  await expect(page.getByTestId("total-pedido")).toHaveText("R$ 35,00");
  await verificaLayout(page, medida);
  await page.screenshot({ path: info.outputPath("passo-2.png") });

  // ---- passo 3: o pagamento só vale depois de confirmado ----
  await continuar(page);
  await expect(passo(3)).toHaveAttribute("aria-current", "step");
  await expect(page.getByTestId("pagamento-a-confirmar")).toBeVisible();
  await expect(passo(4)).toHaveAttribute("data-estado", "travado");
  await expect(continuarBtn).toContainText("Confirme o pagamento");
  await continuarBtn.click({ force: true });
  await expect(passo(3)).toHaveAttribute("aria-current", "step");
  await page.keyboard.press("Control+s"); // não salva: leva ao passo que falta (aqui, o próprio pagamento)
  await expect(page.getByTestId("salvar-pedido")).toHaveCount(0);
  await verificaLayout(page, medida);
  await page.screenshot({ path: info.outputPath("passo-3.png") });
  await confirmarPagamento(page);
  await expect(passo(4)).toHaveAttribute("data-estado", "livre");
  // voltar é livre e mudar o frete desfaz a confirmação
  await page.getByTestId("passo-voltar").click();
  await expect(passo(2)).toHaveAttribute("aria-current", "step");
  await page.getByLabel("Valor do frete", { exact: true }).fill("6");
  await expect(page.getByTestId("total-pedido")).toHaveText("R$ 36,00");
  await passo(3).click();
  await expect(page.getByTestId("pagamento-a-confirmar")).toBeVisible();
  await confirmarPagamento(page);

  // ---- passo 4: revisar e salvar ----
  await page.keyboard.press("Control+s"); // no passo 3 com tudo pronto, Ctrl S leva à revisão
  await expect(passo(4)).toHaveAttribute("aria-current", "step");
  await expect(page.getByTestId("revisao-pedido")).toContainText("Cliente LX20");
  await expect(page.getByTestId("revisao-pedido")).toContainText("36,00");
  await page.getByRole("button", { name: "Editar produtos e serviços" }).click();
  await expect(passo(2)).toHaveAttribute("aria-current", "step");
  await passo(4).click();
  await expect(page.getByLabel("Observação", { exact: true })).toBeVisible();
  await verificaLayout(page, medida);
  await page.screenshot({ path: info.outputPath("passo-4.png") });
  await page.getByLabel("Observação", { exact: true }).fill("Entregar pela manhã");
  await page.getByTestId("salvar-pedido").click();
  await expect(page).toHaveURL(/\/vendas\/[0-9a-f-]+$/);
  const id = page.url().split("/").pop()!;

  // ---- editar: abre no passo 4, com todos os passos livres; salva de qualquer passo ----
  // (a venda nasce na situação «Concretizada», que trava itens, transporte, total e pagamento; as observações seguem editáveis)
  await page.goto(`/vendas/${id}/editar`);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Editar venda");
  await expect(passo(4)).toHaveAttribute("aria-current", "step");
  for (const n of [1, 2, 3]) await expect(passo(n)).not.toHaveAttribute("aria-disabled", "true");
  await expect(page.getByLabel("Observação", { exact: true })).toHaveValue("Entregar pela manhã");
  await expect(page.getByTestId("passo-voltar")).toHaveCount(0);
  await expect(page.getByTestId("aviso-travado")).toBeVisible();
  await page.getByLabel("Observação", { exact: true }).fill("Entregar à tarde");
  await irAoPasso(page, 2);
  await expect(page.getByLabel("Quantidade de Produto LX20", { exact: true })).toBeDisabled();
  await expect(page.getByTestId("salvar-pedido")).toContainText("Atualizar"); // «Atualizar» em qualquer passo
  await verificaLayout(page, medida);
  await page.keyboard.press("Control+s"); // ao editar, Ctrl S salva de qualquer passo
  await expect(page).toHaveURL(new RegExp(`/vendas/${id}$`));
  await expect(page.getByText("Entregar à tarde")).toBeVisible();
});
