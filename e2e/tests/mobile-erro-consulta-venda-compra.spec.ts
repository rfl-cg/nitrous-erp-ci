// ROB-59: consulta que falha dentro de uma ação da pessoa não pode calar. Com a API em 500, o formulário de venda avisa do preço da
// linha (uma vez por linha, sem repetir a cada tecla nem tentar sozinho de novo) e do aviso do cadastro do cliente, e a compra avisa da
// condição de pagamento do fornecedor, a leitura de um código (Enter) que não achou por falha da busca (QUAL-32) e a busca com pausa que falha (QUAL-34). ROB-60: «Recalcular preços» só diz «recalculados» quando a consulta deu certo, e abrir a venda para editar avisa quando a leitura de um item falha. Em todos, a tela segue utilizável. Computador e perfis de toque (a regra vem de `perfil(info)`).
import { expect, test, type Page } from "@playwright/test";
import { hoje } from "./datas";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { caixaBusca, campoBusca, escolherOpcaoToque } from "./helpers/campos";
import { falharLista } from "./helpers/falhar-rota";
import { verificaNaTela } from "./helpers/layout";
import { continuar, escolherCliente, irAoPasso } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const aviso = (page: Page, texto: string) => page.locator(".toast.erro").filter({ hasText: texto });

/** Escolhe o produto na busca do passo «Produtos» (caixa no computador, folha no toque). */
async function adicionarProduto(page: Page, nome: string, toque: boolean) {
  const rotulo = "Buscar produto por nome, código ou leitor";
  await campoBusca(page, toque, rotulo).click();
  await caixaBusca(page, toque, rotulo).fill(nome);
  await page.getByRole("option", { name: new RegExp(nome) }).click();
  await expect(page.getByRole("textbox", { name: `Valor de ${nome}`, exact: true })).toBeVisible();
}

test("venda e compra: a consulta que falha avisa e a tela segue", async ({ page }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque, celular } = perfil(info);
  const email = `rob59.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Erro Consulta ROB59", email);
  const { get, post } = await apiLogada(page.request, email, { verificarGet: true });
  const me = await get("/auth/me");
  const lojas = [{ loja_id: me.loja_atual.id, atual: "50" }];
  // o preço vai na tabela padrão: sem isto ela calcula pelo custo (13,00) e «Recalcular preços» não traz os 20,00 e 15,00 esperados
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  await post("/produtos", { nome: "Produto R59A", custo: "10,00", precos: [{ tabela_id: tabela, valor: "20.00" }], lojas });
  await post("/produtos", { nome: "Produto R59B", custo: "8,00", precos: [{ tabela_id: tabela, valor: "15.00" }], lojas });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente R59", email: "cliente.r59@nitrous.test", aviso_venda: "Cliente com restrição" });
  await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor R59", razao_social: "Fornecedor R59 Ltda", documento: "04221987000125", email: "forn.r59@nitrous.test" });
  // a lista de condições da compra só aparece quando a empresa tem ao menos uma condição
  await post("/financeiro/condicoes-pagamento", { nome: "Condição R59", parcelas: [{ base: "emissao", dias: 30, percentual: "100" }] });

  await test.step("preço da linha: um aviso por linha, sem nova tentativa sozinha", async () => {
    const f = await falharLista(page, /\/v1\/precos\/resolver(\?|$)/, 99);
    await page.goto("/vendas/novo?completo=1");
    await escolherCliente(page, "Cliente R59");
    await continuar(page);
    await adicionarProduto(page, "Produto R59A", toque);
    const preco = aviso(page, "Não foi possível atualizar o preço desta linha. Confira o valor antes de salvar.");
    await expect(preco).toHaveCount(1);
    await verificaNaTela(preco, "aviso do preço");
    expect(f.falhas()).toBe(1);
    // a tela segue: dá para digitar o preço, e a outra linha ganha o próprio aviso sem que a primeira seja consultada de novo
    await page.getByRole("textbox", { name: "Valor de Produto R59A", exact: true }).fill("12,00");
    await adicionarProduto(page, "Produto R59B", toque);
    await expect.poll(() => f.falhas()).toBe(2);
    await expect(page.getByRole("textbox", { name: "Valor de Produto R59A", exact: true })).toHaveValue(/12,00/);
    await f.parar();
  });

  await test.step("ficha do cliente: o aviso do cadastro que não veio vira um aviso", async () => {
    const f = await falharLista(page, /\/v1\/clientes\/[0-9a-f-]{36}(\?|$)/, 99);
    await page.goto("/vendas/novo?completo=1");
    await escolherCliente(page, "Cliente R59");
    const falha = aviso(page, "Não foi possível ler o aviso do cadastro deste cliente. Abra a ficha para conferir.");
    await expect(falha).toHaveCount(1);
    await verificaNaTela(falha, "aviso da ficha do cliente");
    await expect(aviso(page, "Cliente com restrição")).toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await continuar(page); // a tela segue
    await expect(campoBusca(page, toque, "Buscar produto por nome, código ou leitor")).toBeVisible();
    await f.parar();
  });

  await test.step("compra: a condição de pagamento do fornecedor que não veio vira um aviso", async () => {
    const f = await falharLista(page, /\/v1\/fornecedores\/[0-9a-f-]{36}(\?|$)/, 99);
    await page.goto("/estoque/compras-produtos/nova");
    await escolherOpcaoToque(page, toque, "Fornecedor", "Fornecedor R59", /Fornecedor R59/);
    const falha = aviso(page, "Não foi possível ler a condição de pagamento do fornecedor. Selecione a condição na lista.");
    await expect(falha).toHaveCount(1);
    await verificaNaTela(falha, "aviso da condição do fornecedor");
    expect(f.falhas()).toBeGreaterThanOrEqual(1);
    // a tela segue: a lista de condições continua à mão (no celular, na etapa «Pagamento»)
    if (celular) {
      await page.getByRole("button", { name: "Continuar", exact: true }).click();
      await escolherOpcaoToque(page, toque, "Buscar produto por nome, código ou leitor", "Produto R59A", /Produto R59A/);
      await page.getByRole("button", { name: "Continuar", exact: true }).click();
    }
    await expect(page.getByTestId("condicao-pagamento")).toBeVisible();
    await f.parar();
  });

  await test.step("leitor de código: a busca do Enter que falha avisa uma vez e o item não entra (QUAL-32)", async () => {
    const f = await falharLista(page, /\/v1\/itens\/sugestoes(\?|$)/, 99);
    await page.goto("/vendas/novo?completo=1");
    await escolherCliente(page, "Cliente R59");
    await continuar(page);
    const rotulo = "Buscar produto por nome, código ou leitor";
    await campoBusca(page, toque, rotulo).click();
    const entrada = caixaBusca(page, toque, rotulo);
    await entrada.fill("7890000000001");
    await entrada.press("Enter");
    const falha = aviso(page, "Não foi possível buscar o código. Tente novamente.");
    await expect(falha).toHaveCount(1);
    await verificaNaTela(falha, "aviso da busca por código");
    await expect(page.getByRole("textbox", { name: /^Valor de / })).toHaveCount(0);
    await f.parar();
  });

  await test.step("busca com pausa: a consulta que falha avisa uma vez, mesmo digitando mais, e volta quando a consulta volta (QUAL-34)", async () => {
    const f = await falharLista(page, /\/v1\/itens\/sugestoes(\?|$)/, 99);
    await page.goto("/vendas/novo?completo=1");
    await escolherCliente(page, "Cliente R59");
    await continuar(page);
    const rotulo = "Buscar produto por nome, código ou leitor";
    await campoBusca(page, toque, rotulo).click();
    const entrada = caixaBusca(page, toque, rotulo);
    await entrada.fill("Pr");
    const falha = aviso(page, "Não foi possível buscar agora. Tente novamente.");
    await expect(falha).toHaveCount(1);
    await verificaNaTela(falha, "aviso da busca com pausa");
    // mais duas letras: outras consultas falham, mas o aviso não se repete
    const antes = f.falhas();
    await entrada.pressSequentially("od", { delay: 400 });
    await expect.poll(() => f.falhas()).toBeGreaterThan(antes);
    await expect(falha).toHaveCount(1);
    // a consulta volta: a lista aparece
    await f.parar();
    await entrada.pressSequentially("u", { delay: 100 });
    await expect(page.getByRole("option", { name: /Produto R59A/ })).toBeVisible();
  });

  // ROB-60: venda gravada com dois itens a 5,00 e 6,00 (as tabelas dizem 20,00 e 15,00); o botão «Recalcular preços» só existe na edição
  const hojeISO = hoje();
  const sits = await get("/situacoes-pedido");
  const formas = await get("/formas-pagamento");
  const cli = (await get("/clientes?q=Cliente%20R59")).items[0].id;
  const pa = (await get("/produtos?q=Produto%20R59A")).items[0].id;
  const pb = (await get("/produtos?q=Produto%20R59B")).items[0].id;
  const venda = await post("/vendas", {
    cliente_id: cli,
    data: hojeISO,
    situacao_id: sits.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Em aberto").id,
    itens: [
      { item_id: pa, quantidade: "1", valor_unit: "5,00" },
      { item_id: pb, quantidade: "1", valor_unit: "6,00" },
    ],
    parcelas: [{ vencimento: hojeISO, valor: "11", forma_id: formas[0].id }],
  });
  const campoA = () => page.getByRole("textbox", { name: "Valor de Produto R59A", exact: true });
  const campoB = () => page.getByRole("textbox", { name: "Valor de Produto R59B", exact: true });
  const toastTexto = (texto: string) => page.locator(".toast").filter({ hasText: texto });

  await test.step("Recalcular preços: a consulta que falha não diz «recalculados»; depois da falha, o botão tenta de novo", async () => {
    await page.goto(`/vendas/${venda.id}/editar`);
    await irAoPasso(page, 2);
    await expect(campoA()).toHaveValue(/5,00/);
    // todas as consultas falham: só o aviso de falha, os preços ficam como estavam
    const todas = await falharLista(page, /\/v1\/precos\/resolver(\?|$)/, 99);
    await page.getByRole("button", { name: "Recalcular preços" }).click();
    const falha = aviso(page, "Não foi possível recalcular os preços. Confira o valor antes de salvar.");
    await expect(falha).toHaveCount(1);
    await verificaNaTela(falha, "aviso de recalcular com tudo falho");
    await expect(toastTexto("Preços recalculados")).toHaveCount(0);
    expect(todas.falhas()).toBeGreaterThanOrEqual(2);
    await expect(campoA()).toHaveValue(/5,00/);
    await expect(campoB()).toHaveValue(/6,00/);
    await todas.parar();

    // uma de duas falha: o resumo diz «1 de 2» e a linha que falhou mantém o preço
    const uma = await falharLista(page, /\/v1\/precos\/resolver(\?|$)/, 1);
    await page.getByRole("button", { name: "Recalcular preços" }).click();
    const parcial = aviso(page, "Preços recalculados em 1 de 2 linhas. 1 não pôde ser lido: confira o valor antes de salvar.");
    await expect(parcial).toHaveCount(1);
    await verificaNaTela(parcial, "aviso de recalcular parcial");
    expect(uma.falhas()).toBe(1);
    await expect.poll(async () => [await campoA().inputValue(), await campoB().inputValue()].filter((v) => /^(5|6),00/.test(v)).length).toBe(1);
    await uma.parar();

    // a falha anterior não trava o botão: com a API de volta, os dois preços chegam e a frase de sempre aparece
    await page.getByRole("button", { name: "Recalcular preços" }).click();
    await expect(toastTexto("Preços recalculados pelas regras da tabela. Salve para registrar.")).toHaveCount(1);
    await expect(campoA()).toHaveValue(/20,00/);
    await expect(campoB()).toHaveValue(/15,00/);
  });

  await test.step("abrir a venda para editar: um aviso quando a leitura de um item falha, e as linhas seguem", async () => {
    const f = await falharLista(page, /\/v1\/vendas\/item\/[0-9a-f-]{36}(\?|$)/, 1);
    await page.goto(`/vendas/${venda.id}/editar`);
    const falha = aviso(page, "Não foi possível ler os dados de 1 item desta venda (estoque e tabelas de preço). Confira as linhas antes de salvar.");
    await expect(falha).toHaveCount(1);
    await verificaNaTela(falha, "aviso da leitura do item");
    expect(f.falhas()).toBe(1);
    await irAoPasso(page, 2);
    await expect(campoA()).toBeVisible();
    await expect(campoB()).toBeVisible();
    await f.parar();
  });
});
