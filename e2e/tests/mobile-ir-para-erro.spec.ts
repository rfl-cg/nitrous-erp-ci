// UX-22: gravação recusada com erro de campo leva ao primeiro campo com erro (lib/ir-para-erro.ts): o campo fica no
// quadro (fora do topo fixo, da barra de salvar e do teclado), com o foco, e o leitor de tela ouve «Corrija o campo: …».
// Três formulários que antes não rolavam: o orçamento (o erro troca de passo), o lançamento (o erro está no topo e a pessoa
// salvou lá de baixo), este com `prefers-reduced-motion`, e a NF-e (salvar lá de baixo, com rolagem suave: o foco espera o
// fim da rolagem da página). O 422 vem de uma rota interceptada.
// UX-22b: a compra (a quantidade na grade de itens, marcada com `input.invalid`, não com o `Field`) e a cotação (a data no
// topo, com o salvar lá de baixo).
// UX-22c: a conta fixa, num modal (folha no toque): o erro é procurado na camada de cima e o corpo do modal rola até ele.
// UX-22d: a configuração inicial (a UF, no fim dos dados da empresa) e o passo a passo da configuração da NFS-e (as
// informações complementares, no fim das configurações), com e sem `prefers-reduced-motion`: o corpo do passo a passo
// (`.asst-main`), ou a página, na configuração inicial, rola até o campo.
import { expect, test, type Locator, type Page } from "@playwright/test";
import { hoje } from "./datas";
import { configFiscal } from "./helpers/nfse";
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMPO } from "./helpers/tempos";


/** Resposta 422 no formato da API (RFC 9457 com `errors[].location`). */
const recusa = (campo: string, mensagem: string) =>
  respostaProblema(422, "Unprocessable Entity", { type: null, detail: "validation failed", errors: [{ location: `body.${campo}`, message: mensagem }] });

/** O controle está inteiro dentro do conteiner que rola (o corpo do modal ou do passo a passo), fora do cabeçalho e do rodapé. */
async function inteiroDentro(campo: Locator, conteiner: string) {
  return campo.evaluate((el, sel) => {
    const c = el.closest(sel)!.getBoundingClientRect();
    const r = el.getBoundingClientRect();
    return r.top >= c.top - 1 && r.bottom <= c.bottom + 1;
  }, conteiner);
}

/** O controle está inteiro na área livre: abaixo do topo fixo e acima da barra de salvar (e da janela). */
async function inteiroNaAreaLivre(page: Page, campo: Locator) {
  return campo.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const topo = document.querySelector(".top:not([style*='display: none']), .cfg-top, .cel-cabeca, .cel-topo")?.getBoundingClientRect().bottom ?? 0;
    const barra = document.querySelector(".cel-rodape, .savebar, .cfg-foot")?.getBoundingClientRect().top ?? innerHeight;
    return r.top >= Math.max(0, topo) - 1 && r.bottom <= Math.min(innerHeight, barra) + 1;
  });
}

test("salvar com erro de campo leva ao campo, dá o foco e anuncia", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("ux22", info);
  await cadastrarEmpresa(page, "Empresa UX22", email, { nome: "Admin UX22" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const cli = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PF", nome: "Cliente UX22" } });
  expect(cli.ok(), await cli.text()).toBeTruthy();
  const lojas = await (await page.request.get("/v1/lojas", { headers })).json();
  const prod = await page.request.post("/v1/produtos", { headers, data: { nome: "Produto UX22", custo: "5,00", lojas: [{ loja_id: lojas[0].id, atual: "8" }] } });
  expect(prod.ok(), await prod.text()).toBeTruthy();
  // orçamento: a venda criada pela API nasce numa situação que trava desconto e itens (`travado`)
  const prodId = (await prod.json()).id as string;
  const orc = await page.request.post("/v1/orcamentos", { headers, data: { cliente_id: (await cli.json()).id, data: hoje(), itens: [{ item_id: prodId, quantidade: "1" }] } });
  expect(orc.ok(), await orc.text()).toBeTruthy();
  const orcId = (await orc.json()).id as string;
  const anuncio = page.getByTestId("anuncio-erro");

  await test.step("orçamento: o erro do desconto volta ao passo do pagamento e leva ao campo", async () => {
    await page.goto(`/orcamentos/${orcId}/editar`);
    await expect(page.getByTestId("passo-4")).toHaveAttribute("aria-current", "step"); // pedido salvo abre na revisão
    await page.route(`**/v1/orcamentos/${orcId}`, (r) => (r.request().method() === "PUT" ? r.fulfill(recusa("desconto", "Desconto acima do seu limite.")) : r.fallback()));
    await page.getByTestId("salvar-pedido").click();
    await expect(page.getByTestId("passo-3")).toHaveAttribute("aria-current", "step");
    const desconto = page.getByRole("textbox", { name: "Desconto", exact: true });
    await expect(desconto).toBeFocused();
    await expect(desconto).toBeInViewport({ ratio: 1 });
    expect(await inteiroNaAreaLivre(page, desconto), "fora do topo fixo e da barra de salvar").toBe(true);
    await expect(anuncio).toHaveText("Corrija o campo: Desconto");
    await page.unroute(`**/v1/orcamentos/${orcId}`);
  });

  await test.step("lançamento, com menos movimento: salvar lá de baixo com erro no topo sobe até o campo", async () => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.goto("/financeiro/contas-a-pagar/novo");
    const descricao = page.getByTestId("lanc-descricao");
    await descricao.fill("Conta UX22");
    await page.getByTestId("lanc-valor").fill("10,00");
    await descricao.blur();
    // vai ao fim do formulário (a barra de salvar fica presa embaixo)
    await page.locator(".fin-form section.fsec, .fin-cel-form .fin-recolhivel").last().evaluate((el) => el.scrollIntoView({ block: "end", behavior: "instant" }));
    const estavaFora = !(await inteiroNaAreaLivre(page, descricao));
    await page.route("**/v1/financeiro/contas-a-pagar", (r) => (r.request().method() === "POST" ? r.fulfill(recusa("descricao", "Já existe um lançamento com esta descrição.")) : r.fallback()));
    await page.getByTestId("salvar-lancamento").click();
    await expect(page.getByText("Já existe um lançamento com esta descrição.")).toBeVisible();
    await expect(descricao).toBeFocused();
    await expect(descricao).toBeInViewport({ ratio: 1 });
    expect(await inteiroNaAreaLivre(page, descricao), "fora do topo fixo e da barra de salvar").toBe(true);
    await expect(anuncio).toHaveText(/^Corrija o campo: Descrição do pagamento/);
    info.annotations.push({ type: "lançamento", description: estavaFora ? "o campo estava fora da área livre e voltou" : "o formulário cabe inteiro nesta janela" });
    await page.unroute("**/v1/financeiro/contas-a-pagar");
  });

  await test.step("NF-e, com rolagem suave: salvar lá de baixo com erro no intermediador sobe até o campo", async () => {
    await page.emulateMedia({ reducedMotion: "no-preference" });
    const cfg = await page.request.put("/v1/fiscal/config", { headers, data: configFiscal("Empresa UX22 Ltda", "Empresa UX22") });
    expect(cfg.ok(), await cfg.text()).toBeTruthy();
    const unidades = await (await page.request.get("/v1/unidades", { headers })).json();
    const tabelas = await (await page.request.get("/v1/tabelas-preco", { headers })).json();
    const arroz = await page.request.post("/v1/produtos", {
      headers,
      data: {
        nome: "Arroz UX22", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00",
        precos: [{ tabela_id: tabelas[0].id, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, atual: "50" }],
      },
    });
    expect(arroz.ok(), await arroz.text()).toBeTruthy();
    const naturezas = await (await page.request.get("/v1/fiscal/naturezas?per_page=100", { headers })).json();
    const natureza = naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
    // não presencial (2): o campo «Intermediador» aparece no topo da nota
    const nota = await page.request.post("/v1/fiscal/nfe", {
      headers,
      data: {
        natureza_id: natureza.id, presenca: 2, ind_intermed: 0,
        destinatario: { documento: "11444777000161", nome: "Comercial Serra Ltda", ie: "111222333", cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", codigo_municipio: "3550308", uf: "SP" },
        itens: [{ item_id: (await arroz.json()).id, quantidade: "2", valor_unit: "20,00" }],
      },
    });
    expect(nota.ok(), await nota.text()).toBeTruthy();
    const notaId = (await nota.json()).id as string;
    await page.goto(`/fiscal/nfe/${notaId}/editar`);
    await expect(page.getByRole("heading", { name: "Editar NF-e" })).toBeVisible();
    const intermediador = page.getByLabel("Intermediador", { exact: true });
    await expect(intermediador).toBeVisible();
    // vai ao fim da nota (os totais; a barra de salvar fica presa embaixo)
    await page.getByTestId("total-nota").evaluate((el) => el.scrollIntoView({ block: "end", behavior: "instant" }));
    const estavaFora = !(await inteiroNaAreaLivre(page, intermediador));
    await page.route(`**/v1/fiscal/nfe/${notaId}`, (r) => (r.request().method() === "PUT" ? r.fulfill(recusa("intermediador_id", "Escolha o intermediador da venda.")) : r.fallback()));
    await page.getByTestId("salvar-nota").click();
    await expect(page.getByText("Escolha o intermediador da venda.")).toBeVisible();
    await expect(intermediador).toBeFocused();
    await expect(intermediador).toBeInViewport({ ratio: 1 });
    expect(await inteiroNaAreaLivre(page, intermediador), "fora do topo fixo e da barra de salvar").toBe(true);
    await expect(anuncio).toHaveText("Corrija o campo: Intermediador");
    info.annotations.push({ type: "NF-e", description: estavaFora ? "o campo estava fora da área livre e voltou" : "a nota cabe inteira nesta janela" });
    await page.unroute(`**/v1/fiscal/nfe/${notaId}`);
  });

  const { celular } = perfil(info);

  await test.step("compra: erro na quantidade da grade de itens leva à célula, dá o foco e anuncia", async () => {
    const forn = await page.request.post("/v1/fornecedores", { headers, data: { tipo_pessoa: "PJ", nome: "Fornecedor UX22b", razao_social: "Fornecedor UX22b Ltda", documento: "11444777000161", email: "forn.ux22b@nitrous.test" } });
    expect(forn.ok(), await forn.text()).toBeTruthy();
    const fornId = (await forn.json()).id as string;
    const compra = await page.request.post("/v1/compras-produtos", { headers, data: { fornecedor_id: fornId, data_emissao: hoje(), itens: [{ item_id: prodId, quantidade: "1", custo_unit: "5,00" }] } });
    expect(compra.ok(), await compra.text()).toBeTruthy();
    const compraId = (await compra.json()).id as string;
    await page.goto(`/estoque/compras-produtos/${compraId}/editar`);
    await expect(page.getByTestId("salvar-compra")).toBeEnabled();
    const quantidade = page.getByRole("textbox", { name: "Quantidade de Produto UX22", exact: true });
    await expect(quantidade).toBeVisible();
    // vai ao fim da compra (pagamento e observações; a barra de salvar fica presa embaixo)
    if (!celular) await page.locator("section.fsec").last().evaluate((el) => el.scrollIntoView({ block: "end", behavior: "instant" }));
    const estavaFora = !(await inteiroNaAreaLivre(page, quantidade));
    await page.route(`**/v1/compras-produtos/${compraId}`, (r) => (r.request().method() === "PUT" ? r.fulfill(recusa("itens.0.quantidade", "Informe a quantidade.")) : r.fallback()));
    await page.getByTestId("salvar-compra").click();
    await expect(page.getByText("Informe a quantidade.")).toBeVisible();
    await expect(quantidade).toBeFocused();
    await expect(quantidade).toBeInViewport({ ratio: 1 });
    expect(await inteiroNaAreaLivre(page, quantidade), "fora do topo fixo e da barra de salvar").toBe(true);
    await expect(anuncio).toHaveText("Corrija o campo: Quantidade de Produto UX22");
    info.annotations.push({ type: "compra", description: `${celular ? "celular" : "janela larga"}: ${estavaFora ? "a célula estava fora da área livre e voltou" : "a compra cabe inteira nesta janela"}` });
    await page.unroute(`**/v1/compras-produtos/${compraId}`);
  });

  await test.step("cotação: salvar lá de baixo com erro na data sobe até o campo", async () => {
    if (celular) {
      // CEL-10: no celular, edição usa FormularioPartes; salvar na aba «Envio» com erro em «data» volta para a aba «Dados» e foca o campo
      const forns = await (await page.request.get("/v1/fornecedores?q=Fornecedor%20UX22b", { headers })).json();
      const cot = await page.request.post("/v1/cotacoes", { headers, data: { data: "2026-11-10", fornecedores: [{ fornecedor_id: forns.items[0].id, email: "forn.ux22b@nitrous.test" }], itens: [{ item_id: prodId, quantidade: "1" }] } });
      expect(cot.ok(), await cot.text()).toBeTruthy();
      const cotId = (await cot.json()).id as string;
      await page.goto(`/estoque/cotacoes/${cotId}/editar`);
      await page.getByRole("tab", { name: "Envio" }).click();
      await page.route(`**/v1/cotacoes/${cotId}`, (r) => (r.request().method() === "PUT" ? r.fulfill(recusa("data", "Informe a data da cotação.")) : r.fallback()));
      await page.getByTestId("salvar-cotacao").click();
      const data = page.locator('input[aria-label="Data"]');
      await expect(page.getByText("Informe a data da cotação.")).toBeVisible();
      await expect(data).toBeFocused();
      await expect(data).toBeInViewport({ ratio: 1 });
      expect(await inteiroNaAreaLivre(page, data), "fora do topo fixo e da barra de salvar").toBe(true);
      await expect(anuncio).toHaveText(/^Corrija o campo: Data/);
      await page.unroute(`**/v1/cotacoes/${cotId}`);
      return;
    }
    await page.goto("/estoque/cotacoes/nova");
    await expect(page.getByRole("heading", { name: "Nova cotação" })).toBeVisible();
    const data = page.locator('input[aria-label="Data"]');
    await expect(data).toBeVisible();
    await page.locator("section.fsec").last().evaluate((el) => el.scrollIntoView({ block: "end", behavior: "instant" }));
    const estavaFora = !(await inteiroNaAreaLivre(page, data));
    await page.route("**/v1/cotacoes", (r) => (r.request().method() === "POST" ? r.fulfill(recusa("data", "Informe a data da cotação.")) : r.fallback()));
    await page.getByTestId("salvar-cotacao").click();
    await expect(page.getByText("Informe a data da cotação.")).toBeVisible();
    await expect(data).toBeFocused();
    await expect(data).toBeInViewport({ ratio: 1 });
    expect(await inteiroNaAreaLivre(page, data), "fora do topo fixo e da barra de salvar").toBe(true);
    await expect(anuncio).toHaveText(/^Corrija o campo: Data/);
    info.annotations.push({ type: "cotação", description: `${celular ? "celular" : "janela larga"}: ${estavaFora ? "o campo estava fora da área livre e voltou" : "a cotação cabe inteira nesta janela"}` });
    await page.unroute("**/v1/cotacoes");
  });

  await test.step("conta fixa (modal): salvar com o corpo rolado até o fim leva ao campo do topo do modal", async () => {
    await page.goto("/financeiro/contas-fixas");
    await page.getByTestId("nova-fixa").click();
    const modal = page.getByRole("dialog");
    const descricao = modal.getByTestId("fixa-descricao");
    await expect(descricao).toBeVisible();
    await descricao.fill("Aluguel UX22c");
    await modal.getByTestId("fixa-valor").fill("100,00");
    // vai ao fim do corpo do modal (a observação)
    await modal.locator(".f").last().evaluate((el) => el.scrollIntoView({ block: "end", behavior: "instant" }));
    await page.route("**/v1/financeiro/contas-fixas", (r) => (r.request().method() === "POST" ? r.fulfill(recusa("descricao", "Já existe uma conta fixa com esta descrição.")) : r.fallback()));
    await modal.getByTestId("salvar-fixa").click();
    await expect(modal.getByText("Já existe uma conta fixa com esta descrição.")).toBeVisible();
    await expect(descricao).toBeFocused();
    await expect(descricao).toBeInViewport({ ratio: 1 });
    // inteiro dentro do corpo do modal (fora do cabeçalho e do rodapé de botões)
    expect(await inteiroDentro(descricao, celular ? ".cel-folha-corpo" : ".modal-body"), "dentro do corpo do modal").toBe(true);
    await expect(anuncio).toHaveText(/^Corrija o campo: Descrição da conta fixa/);
    info.annotations.push({ type: "conta fixa", description: celular ? "celular: folha" : "modal" });
    await page.unroute("**/v1/financeiro/contas-fixas");
  });

  // UX-22d: a largura da janela (não o nome do perfil) diz se o passo a passo cabe inteiro
  const largura = page.viewportSize()?.width ?? 0;

  await test.step("configuração inicial, com menos movimento: erro na UF, no fim dos dados da empresa, leva ao campo", async () => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.goto("/configurar?passo=cnpj");
    await page.getByTestId("cfg-a-mao").or(page.getByTestId("cfg-corrigir")).click();
    const manual = page.getByTestId("cfg-manual");
    // pelo papel: o `getByLabel` lê o texto do <label> inteiro (com as opções e, depois, a mensagem de erro), e «UF» exato nunca casa
    const uf = manual.getByRole("combobox", { name: /^UF/ });
    await expect(uf).toBeVisible();
    // volta ao topo da página; a UF fica no fim da tela
    await page.evaluate(() => window.scrollTo({ top: 0, behavior: "instant" }));
    const estavaFora = !(await inteiroNaAreaLivre(page, uf));
    await page.route("**/v1/lojas/*/empresa", (r) => (r.request().method() === "PUT" ? r.fulfill(recusa("uf", "Escolha o estado da loja.")) : r.fallback()));
    await page.getByTestId("cfg-continuar").click();
    await expect(manual.getByText("Escolha o estado da loja.")).toBeVisible();
    await expect(uf).toBeVisible(); // continua na tela da empresa
    await expect(uf).toBeFocused();
    await expect(uf).toBeInViewport({ ratio: 1 });
    expect(await inteiroNaAreaLivre(page, uf), "fora do topo fixo e do rodapé").toBe(true);
    await expect(anuncio).toHaveText("Corrija o campo: UF");
    info.annotations.push({ type: "primeiro acesso", description: `${largura}px: ${estavaFora ? "a UF estava fora da área livre e voltou" : "a tela cabe inteira nesta janela"}` });
    await page.unroute("**/v1/lojas/*/empresa");
  });

  await test.step("NFS-e, com rolagem suave: erro nas informações complementares, no fim das configurações, leva ao campo", async () => {
    await page.emulateMedia({ reducedMotion: "no-preference" });
    await page.goto("/fiscal/nfse/configuracoes");
    await expect(page.getByTestId("nfse-im")).toBeVisible();
    await page.getByTestId("nfse-avancar").click();
    if (celular) {
      // CEL-15B: no celular a configuração da NFS-e roda em Tela (rolagem da janela), sem o invólucro `.asst`
      await expect(page.getByRole("heading", { name: "Certificado digital" })).toBeVisible();
      await page.getByRole("button", { name: "Configurar depois" }).click();
      await expect(page.getByTestId("nfse-serie")).toBeVisible();
      const infoCompl = page.getByLabel("Informações complementares da NFS-e");
      await expect(infoCompl).toBeVisible();
      await page.evaluate(() => window.scrollTo({ top: 0, behavior: "instant" }));
      const estavaFora = !(await inteiroNaAreaLivre(page, infoCompl));
      const rotaConfig = (u: URL) => u.pathname === "/v1/fiscal/nfse/config";
      await page.route(rotaConfig, (r) => (r.request().method() === "PUT" ? r.fulfill(recusa("info_complementar", "As informações complementares passam de 2000 caracteres.")) : r.fallback()));
      await page.getByTestId("nfse-avancar").click();
      await expect(page.getByText("As informações complementares passam de 2000 caracteres.")).toBeVisible();
      await expect(page.getByTestId("nfse-serie")).toBeVisible();
      await expect(infoCompl).toBeFocused();
      await expect(infoCompl).toBeInViewport({ ratio: 1 });
      expect(await inteiroNaAreaLivre(page, infoCompl), "fora do topo fixo e do rodapé").toBe(true);
      await expect(anuncio).toHaveText("Corrija o campo: Informações complementares");
      info.annotations.push({ type: "NFS-e", description: `${largura}px: ${estavaFora ? "o campo estava fora da área livre e voltou" : "a etapa cabe inteira nesta janela"}` });
      await page.unroute(rotaConfig);
    } else {
      const asst = page.locator(".asst");
      await expect(asst.getByRole("heading", { name: "Certificado digital" })).toBeVisible();
      await asst.getByRole("button", { name: "Configurar depois" }).click();
      await expect(page.getByTestId("nfse-serie")).toBeVisible();
      const infoCompl = asst.getByLabel("Informações complementares da NFS-e");
      await expect(infoCompl).toBeVisible();
      await asst.locator(".asst-main").evaluate((el) => el.scrollTo({ top: 0, behavior: "instant" }));
      const estavaFora = !(await inteiroDentro(infoCompl, ".asst-main"));
      const rotaConfig = (u: URL) => u.pathname === "/v1/fiscal/nfse/config";
      await page.route(rotaConfig, (r) => (r.request().method() === "PUT" ? r.fulfill(recusa("info_complementar", "As informações complementares passam de 2000 caracteres.")) : r.fallback()));
      await page.getByTestId("nfse-avancar").click();
      await expect(asst.getByText("As informações complementares passam de 2000 caracteres.")).toBeVisible();
      await expect(page.getByTestId("nfse-serie")).toBeVisible(); // continua nas configurações
      await expect(infoCompl).toBeFocused();
      await expect(infoCompl).toBeInViewport({ ratio: 1 });
      expect(await inteiroDentro(infoCompl, ".asst-main"), "dentro do corpo do passo a passo").toBe(true);
      await expect(anuncio).toHaveText("Corrija o campo: Informações complementares");
      info.annotations.push({ type: "NFS-e", description: `${largura}px: ${estavaFora ? "o campo estava fora do quadro e voltou" : "a etapa cabe inteira nesta janela"}` });
      await page.unroute(rotaConfig);
    }
  });
});
