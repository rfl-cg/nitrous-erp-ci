import { expect, test } from "@playwright/test";
import { verificaLayout, aplicarTema, emTodasAsLarguras } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// YT-01 — item da NF-e do fornecedor sem cadastro: «Cadastrar como produto novo» e «Ignorar (uso e consumo)»,
// além do «Vincular a…» de sempre. Desktop e perfis de toque.
// nfe:ok XML de compra com três itens (GTIN, CEST), duplicata e chave literal, sem protocolo nem destinatário: o helper gera uma nota autorizada de um item só
const NFE = `<?xml version="1.0" encoding="UTF-8"?>
<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe29261104221987000125550010000411011000411016" versao="4.00">
<ide><nNF>41101</nNF><dhEmi>2026-11-05T10:00:00-03:00</dhEmi></ide>
<emit><CNPJ>04221987000125</CNPJ><xNome>DISTRIBUIDORA SUL LTDA</xNome><xFant>SUL</xFant><IE>203887769</IE></emit>
<det nItem="1"><prod><cProd>CAN-77</cProd><cEAN>7896000000026</cEAN><xProd>CANETA AZUL CX C/50</xProd><NCM>96081000</NCM><CEST>2800100</CEST><uCom>CX</uCom><qCom>4.0000</qCom><vUnCom>20.0000</vUnCom><vProd>80.00</vProd></prod><imposto></imposto></det>
<det nItem="2"><prod><cProd>LIMP-1</cProd><cEAN>SEM GTIN</cEAN><xProd>DETERGENTE 500ML</xProd><NCM>34022000</NCM><uCom>UN</uCom><qCom>10</qCom><vUnCom>3.00</vUnCom><vProd>30.00</vProd></prod><imposto></imposto></det>
<det nItem="3"><prod><cProd>VINC-9</cProd><cEAN>SEM GTIN</cEAN><xProd>PRENDEDOR DE FOLHAS</xProd><NCM>84729000</NCM><uCom>UN</uCom><qCom>2</qCom><vUnCom>15.00</vUnCom><vProd>30.00</vProd></prod><imposto></imposto></det>
<total><ICMSTot><vFrete>0.00</vFrete><vDesc>0.00</vDesc><vNF>140.00</vNF></ICMSTot></total>
<cobr><dup><nDup>001</nDup><dVenc>2026-12-05</dVenc><vDup>140.00</vDup></dup></cobr>
</infNFe></NFe></nfeProc>`;

test("compra pela NF-e: item sem cadastro vira produto novo, é ignorado ou vinculado", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque: touch, celular } = perfil(info); // com toque a busca abre numa janela
  const email = emailUnico("yt01", info);
  await cadastrarEmpresa(page, "Papelaria YT01", email, { nome: "Admin YT01" });
  const { cabecalho, get, post } = await apiLogada(page.request, email);
  const lojas = await get("/lojas");
  const forn = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Distribuidora Sul", razao_social: "Distribuidora Sul Ltda", documento: "04221987000125", email: "sul@nitrous.test" });
  const grampeador = await post("/produtos", { nome: "Grampeador de mesa", custo: "15,00", lojas: [{ loja_id: lojas[0].id, atual: "0" }] });
  const leitura = await page.request.post("/v1/compras/xml", { headers: cabecalho, multipart: { arquivo: { name: "nota.xml", mimeType: "text/xml", buffer: Buffer.from(NFE) } } });
  expect(leitura.ok(), await leitura.text()).toBeTruthy();
  const previa = await leitura.json();
  // o grampeador já tem cadastro: o «Vincular a…» continua valendo para o que a leitura não casa sozinha
  await page.goto("/estoque/compras-produtos");
  await page.evaluate((p) => sessionStorage.setItem("compra-xml", JSON.stringify(p)), previa);
  await page.goto("/estoque/compras-produtos/nova");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(page.getByText("3 itens da nota sem produto no cadastro")).toBeVisible();
  const caneta = page.getByTestId("item-nfe-cadastrar");
  if (celular) {
    // CEL-10: no celular cada item sem vínculo abre a folha de vínculo ao tocar em «Vincular»
    await expect(page.getByTestId("xml-vincular")).toHaveCount(3);
  } else {
    await expect(caneta).toHaveCount(3);
    await expect(page.getByLabel("Vincular a…", { exact: true })).toHaveCount(3);
  }
  if (touch) await verificaLayout(page, { formularios: true });

  // 1) caneta: produto novo com os dados da nota
  if (celular) await page.getByTestId("xml-vincular").first().click();
  await caneta.first().click();
  await expect(page.getByText("Produto «CANETA AZUL CX C/50» cadastrado e incluído na compra.")).toBeVisible();
  if (celular) {
    await expect(page.getByRole("list", { name: "Produtos vinculados" })).toContainText(/CANETA AZUL CX C\/50[\s\S]*4\s*CX[\s\S]*R\$\s*20,00[\s\S]*R\$\s*80,00/);
    await expect(page.locator("body")).not.toContainText("NaN");
  } else await expect(page.getByLabel("Quantidade de CANETA AZUL CX C/50")).toHaveValue("4");
  // 2) detergente: ignorado, só financeiro
  if (celular) await page.getByTestId("xml-vincular").first().click();
  await page.getByTestId("item-nfe-ignorar").first().click();
  await expect(page.getByTestId("linha-uso-consumo")).toBeVisible();
  if (celular) {
    await expect(page.getByRole("list", { name: "Produtos vinculados" })).toContainText(/Uso e consumo[\s\S]*Quantidade\s*10[\s\S]*R\$\s*3,00[\s\S]*R\$\s*30,00/);
    await expect(page.locator("body")).not.toContainText("NaN");
  } else await expect(page.getByLabel("Quantidade de Uso e consumo")).toHaveValue("10");
  // 3) grampeador: «Vincular a…» como sempre
  if (celular) await page.getByTestId("xml-vincular").first().click();
  if (touch) {
    await page.getByRole("button", { name: "Vincular a…", exact: true }).click();
    await page.getByRole("dialog").getByRole("textbox").fill("Grampeador");
  } else await page.getByLabel("Vincular a…", { exact: true }).fill("Grampeador");
  await page.getByRole("option", { name: /Grampeador de mesa/ }).first().click();
  await expect(page.getByText(/(item|itens) da nota sem produto no cadastro/)).toHaveCount(0);
  if (touch) await verificaLayout(page, { formularios: true });
  for (const theme of ["light", "dark"]) {
    await aplicarTema(page, theme);
    await page.screenshot({ path: info.outputPath(`yt01-${theme}.png`) });
  }
  await aplicarTema(page, "light");
  await page.getByTestId("salvar-compra").click();
  await expect(page.getByText(/Compra nº \d+ salva/)).toBeVisible();

  // efeitos: produto novo no estoque ao custo da nota, detergente só no financeiro (140 no total)
  const prods = await get("/produtos?q=CANETA");
  expect(prods.items).toHaveLength(1);
  const novo = await get(`/produtos/${prods.items[0].id}`);
  expect(novo.ncm).toBe("96081000");
  expect(novo.cest).toBe("2800100");
  expect(novo.fornecedores[0].codigo_no_fornecedor).toBe("CAN-77");
  expect(Number(novo.lojas[0].atual)).toBe(4);
  const sem = await get("/produtos?q=DETERGENTE");
  expect(sem.items).toHaveLength(0);
  const g = await get(`/produtos/${grampeador.id}`);
  expect(Number(g.lojas[0].atual)).toBe(2);
  const compras = await get("/compras-produtos");
  expect(compras.items[0].total).toBe("140.00");
  expect(forn.id).toBeTruthy();
});

// CT-10 — o item que é bem do ativo imobilizado: só financeiro, sem estoque, e a marca continua depois de reabrir a compra.
test("compra pela NF-e: item marcado como ativo imobilizado, ao lado do uso e consumo", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque: touch, celular } = perfil(info);
  const email = emailUnico("ct10", info);
  await cadastrarEmpresa(page, "Mercado CT10", email, { nome: "Admin CT10" });
  const { cabecalho, get, post } = await apiLogada(page.request, email);
  await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Distribuidora Sul", razao_social: "Distribuidora Sul Ltda", documento: "04221987000125", email: "sul@nitrous.test" });
  const leitura = await page.request.post("/v1/compras/xml", { headers: cabecalho, multipart: { arquivo: { name: "nota.xml", mimeType: "text/xml", buffer: Buffer.from(NFE) } } });
  expect(leitura.ok(), await leitura.text()).toBeTruthy();
  await page.goto("/estoque/compras-produtos");
  await page.evaluate((p) => sessionStorage.setItem("compra-xml", JSON.stringify(p)), await leitura.json());
  await page.goto("/estoque/compras-produtos/nova");
  await expect(page.getByText("3 itens da nota sem produto no cadastro")).toBeVisible();
  if (celular) await page.getByTestId("xml-vincular").first().click();
  await page.getByTestId("item-nfe-ativo").first().click();
  await expect(page.getByTestId("linha-ativo")).toHaveText("Ativo imobilizado · sem estoque, só financeiro");
  if (celular) {
    await expect(page.getByRole("list", { name: "Produtos vinculados" })).toContainText(/Ativo imobilizado[\s\S]*Quantidade\s*4[\s\S]*R\$\s*20,00[\s\S]*R\$\s*80,00/);
    await expect(page.locator("body")).not.toContainText("NaN");
  } else await expect(page.getByLabel("Quantidade de Ativo imobilizado")).toHaveValue("4");
  if (celular) await page.getByTestId("xml-vincular").first().click();
  await page.getByTestId("item-nfe-ignorar").first().click();
  await expect(page.getByTestId("linha-uso-consumo")).toBeVisible();
  // a largura toda, nos dois temas, com o botão novo ainda na lista
  await emTodasAsLarguras(page, async ({ width, tema }) => {
    await verificaLayout(page, { minimo: touch ? 44 : 0, formularios: touch });
    await page.screenshot({ path: info.outputPath(`ct10-${width}-${tema}.png`), fullPage: true });
  }, { larguras: touch ? [page.viewportSize()!.width] : [1920, 1366], redimensionar: !touch });
  await aplicarTema(page, "light");
  if (celular) await page.getByTestId("xml-vincular").first().click();
  await page.getByTestId("item-nfe-cadastrar").first().click();
  await expect(page.getByText(/(item|itens) da nota sem produto no cadastro/)).toHaveCount(0);
  await page.getByTestId("salvar-compra").click();
  await expect(page.getByText(/Compra nº \d+ salva/)).toBeVisible();

  const id = (await get("/compras-produtos")).items[0].id;
  const marcas = async () => (await get(`/compras-produtos/${id}`)).itens.map((i: { nome: string; ativo_imobilizado?: boolean; uso_consumo: boolean }) => `${i.nome}:${i.ativo_imobilizado === true}:${i.uso_consumo}`).sort();
  const esperado = ["Ativo imobilizado:true:false", "PRENDEDOR DE FOLHAS:false:false", "Uso e consumo:false:true"];
  expect(await marcas()).toEqual(esperado);
  // reabrir e salvar de novo não perde a marca
  await page.goto(`/estoque/compras-produtos/${id}/editar`);
  await expect(page.getByTestId("linha-ativo")).toBeVisible();
  await page.getByTestId("salvar-compra").click();
  await expect(page.getByText(/Compra nº \d+ salva/)).toBeVisible();
  expect(await marcas()).toEqual(esperado);
});

// CT-10 — a linha que já está na compra (cadastrada pela nota, ligada a um produto ou digitada) se marca pelo menu dela.
test("compra: a linha do produto é marcada como uso e consumo ou ativo pelo menu da linha", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque: touch, celular } = perfil(info);
  const email = emailUnico("ct10menu", info);
  await cadastrarEmpresa(page, "Oficina CT10", email, { nome: "Admin CT10" });
  const { cabecalho, get, post } = await apiLogada(page.request, email);
  const lojas = await get("/lojas");
  const forn = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Distribuidora Sul", razao_social: "Distribuidora Sul Ltda", documento: "04221987000125", email: "sul@nitrous.test" });
  const leitura = await page.request.post("/v1/compras/xml", { headers: cabecalho, multipart: { arquivo: { name: "nota.xml", mimeType: "text/xml", buffer: Buffer.from(NFE) } } });
  expect(leitura.ok(), await leitura.text()).toBeTruthy();
  const linhas = async (id: string) =>
    (await get(`/compras-produtos/${id}`)).itens.map((i: { nome: string; detalhes: string; n_item_xml?: number | null; ativo_imobilizado?: boolean; uso_consumo: boolean }) => `${i.nome}|${i.detalhes}|${i.n_item_xml ?? ""}|${i.ativo_imobilizado === true}|${i.uso_consumo}`);
  const marcar = async (nome: string, marca: "uso e consumo" | "ativo imobilizado") => {
    await page.getByRole("button", { name: `Mais opções de ${nome}`, exact: true }).click();
    await page.getByRole("button", { name: `Marcar como ${marca}`, exact: true }).click();
    // a linha é montada de novo com o serviço da marca: o foco volta ao «Mais opções» dela
    await expect(page.getByRole("button", { name: `Mais opções de ${marca === "uso e consumo" ? "Uso e consumo" : "Ativo imobilizado"}`, exact: true })).toBeFocused();
  };

  // item da NF-e que já virou linha de produto: marcar mantém a ligação com o item da nota
  await page.goto("/estoque/compras-produtos");
  await page.evaluate((p) => sessionStorage.setItem("compra-xml", JSON.stringify(p)), await leitura.json());
  await page.goto("/estoque/compras-produtos/nova");
  await expect(page.getByText("3 itens da nota sem produto no cadastro")).toBeVisible();
  if (celular) await page.getByTestId("xml-vincular").first().click();
  await page.getByTestId("item-nfe-cadastrar").first().click();
  if (!celular) await expect(page.getByLabel("Quantidade de CANETA AZUL CX C/50")).toHaveValue("4");
  if (celular) await page.getByTestId("xml-vincular").first().click();
  await page.getByTestId("item-nfe-ignorar").first().click();
  await expect(page.getByTestId("linha-uso-consumo")).toHaveCount(1);
  if (celular) await page.getByTestId("xml-vincular").first().click();
  await page.getByTestId("item-nfe-ignorar").first().click();
  await expect(page.getByTestId("linha-uso-consumo")).toHaveCount(2);
  if (celular) {
    // CEL-10: na conferência do XML no celular, tocar no item vinculado abre a folha do editor da linha
    await page.getByRole("list", { name: "Produtos vinculados" }).getByRole("button", { name: /CANETA AZUL CX C\/50/ }).click();
    await marcar("CANETA AZUL CX C/50", "ativo imobilizado");
    await expect(page.getByRole("dialog").getByTestId("linha-ativo")).toBeVisible();
    await expect(page.getByLabel("Quantidade de Ativo imobilizado")).toHaveValue("4");
    await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).click();
  } else {
    await marcar("CANETA AZUL CX C/50", "ativo imobilizado");
    await expect(page.getByTestId("linha-ativo")).toBeVisible();
    await expect(page.getByLabel("Quantidade de Ativo imobilizado")).toHaveValue("4");
  }
  await page.getByTestId("salvar-compra").click();
  await expect(page.getByText(/Compra nº \d+ salva/)).toBeVisible();
  const daNota = (await get("/compras-produtos")).items[0].id;
  expect(await linhas(daNota)).toContain("Ativo imobilizado|CANETA AZUL CX C/50|1|true|false");

  // compra digitada: o produto lançado vira uso e consumo, e a marca pode ser trocada
  const balanca = await post("/produtos", { nome: "Balança de balcão", custo: "300,00", lojas: [{ loja_id: lojas[0].id, atual: "0" }] });
  const digitada = await post("/compras-produtos", { fornecedor_id: forn.id, data_emissao: "2026-11-06", itens: [{ item_id: balanca.id, quantidade: "1", custo_unit: "300" }] });
  await page.goto(`/estoque/compras-produtos/${digitada.id}/editar`);
  await expect(page.getByLabel("Quantidade de Balança de balcão")).toHaveValue("1");
  await emTodasAsLarguras(page, async ({ width, tema }) => {
    await verificaLayout(page, { minimo: touch ? 44 : 0, formularios: touch });
    if (!celular) {
      // o «Remover» fica como era antes do menu: sozinho na célula, no começo dela, com o tamanho dos botões de ícone
      const remover = await page.getByRole("button", { name: "Remover Balança de balcão" }).evaluate((b) => {
        const r = b.getBoundingClientRect();
        return { celula: b.parentElement!.tagName, recuo: r.left - b.parentElement!.getBoundingClientRect().left, largura: Math.round(r.width), altura: Math.round(r.height) };
      });
      expect([remover.celula, remover.largura, remover.altura], `«Remover» em ${width}px`).toEqual(["TD", touch ? 44 : 36, touch ? 44 : 36]);
      expect(remover.recuo, `«Remover» saiu do lugar em ${width}px`).toBeLessThanOrEqual(17);
      // o menu da linha não alarga a tabela: esconder o gatilho não muda o quanto o «Remover» passa do quadro (em 1280 a tabela
      // de produtos já passava alguns pixels antes dele; de 1366 para cima cabe inteiro)
      const sobra = () => page.getByRole("button", { name: "Remover Balança de balcão" }).evaluate((b) => b.getBoundingClientRect().right - b.closest(".table-wrap")!.getBoundingClientRect().right);
      const gatilho = page.getByTestId("linha-marcar"); // pelo id: escondido, ele sai da árvore de acessibilidade
      const comMenu = await sobra();
      await gatilho.evaluate((b) => (b.style.display = "none"));
      expect(comMenu, `o menu alargou a tabela em ${width}px`).toBeCloseTo(await sobra(), 0);
      await gatilho.evaluate((b) => (b.style.display = ""));
      if (touch || width >= 1366) expect(comMenu, `«Remover» fora do quadro em ${width}px`).toBeLessThanOrEqual(1);
    }
    await page.screenshot({ path: info.outputPath(`ct10-menu-${width}-${tema}.png`), fullPage: true });
  }, { larguras: touch ? [page.viewportSize()!.width] : [1920, 1366, 1280], redimensionar: !touch });
  await aplicarTema(page, "light");
  await marcar("Balança de balcão", "uso e consumo");
  await expect(page.getByTestId("linha-uso-consumo")).toBeVisible();
  await marcar("Uso e consumo", "ativo imobilizado");
  await expect(page.getByTestId("linha-ativo")).toBeVisible();
  await page.getByTestId("salvar-compra").click();
  await expect(page.getByText(/Compra nº \d+ salva/)).toBeVisible();
  expect(await linhas(digitada.id)).toEqual(["Ativo imobilizado|Balança de balcão||true|false"]);

  // linha «por embalagem», com escolha de embalagem e nome longo: nada cobre o «Mais opções» e ele não cobre os detalhes
  const lojasDe = [{ loja_id: lojas[0].id, atual: "0" }];
  const fardo = await post("/produtos", { nome: "Refrigerante de cola em garrafa retornável de 2 litros", custo: "5,00", fator_compra: "12", lojas: lojasDe });
  const detergente = await post("/produtos", { nome: "Detergente", custo: "2,00", lojas: lojasDe });
  const caixas = await post(`/produtos/${detergente.id}/embalagens`, { nome: "Caixa com 6", sigla: "CXD", fator: "6", uso: "compra" });
  const embalada = await post("/compras-produtos", { fornecedor_id: forn.id, data_emissao: "2026-11-06", itens: [
    { item_id: fardo.id, quantidade: "1", custo_unit: "60", em_embalagem: true },
    { item_id: detergente.id, quantidade: "2", custo_unit: "12", embalagem_id: caixas.embalagens.find((e: { sigla: string }) => e.sigla === "CXD")!.id },
  ] });
  await page.goto(`/estoque/compras-produtos/${embalada.id}/editar`);
  await expect(page.getByRole("checkbox", { name: /Por embalagem/ })).toBeChecked();
  // produto sem unidade: o estoque conta em «un.», não na sigla da embalagem
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 CXD com 6 cada: 12 un. entram no estoque");
  // o código não encosta na caixinha nem na escolha da embalagem que vem na mesma linha (tabela do computador/tablet)
  if (!celular) {
    for (const escolha of [page.getByRole("checkbox", { name: /Por embalagem/ }), page.getByTestId("unidade-da-linha")]) {
      const folga = await escolha.evaluate((el) => {
        const alvo = el.closest("label") ?? el;
        const codigo = alvo.previousElementSibling!.getBoundingClientRect();
        const caixa = alvo.getBoundingClientRect();
        return caixa.top >= codigo.bottom - 1 ? null : caixa.left - codigo.right; // null: foi para a linha de baixo
      });
      if (folga !== null) expect(folga).toBeGreaterThanOrEqual(6);
    }
  }
  await expect(page.getByTestId("linha-marcar")).toHaveCount(2);
  await emTodasAsLarguras(page, async ({ width }) => {
    if (!celular) {
      const tampados = await page.getByTestId("linha-marcar").evaluateAll((botoes) => botoes.flatMap((b) => {
        b.scrollIntoView({ block: "center", inline: "nearest" });
        const r = b.getBoundingClientRect();
        const falhas = [1, r.width / 2, r.width - 1].filter((dx) => !b.contains(document.elementFromPoint(r.left + dx, r.top + r.height / 2)))
          .map((dx) => `${b.getAttribute("aria-label")}: coberto a ${Math.round(dx)} px`);
        // e o campo vizinho continua inteiro para o ponteiro
        const campo = b.closest("tr")!.querySelector<HTMLInputElement>("input.txt")!;
        const c = campo.getBoundingClientRect();
        if (document.elementFromPoint(c.left + 2, c.top + 4) !== campo) falhas.push(`${b.getAttribute("aria-label")}: cobre os detalhes`);
        return falhas;
      }));
      expect(tampados, `em ${width}px`).toEqual([]);
    }
    await verificaLayout(page, { minimo: touch ? 44 : 0, formularios: touch });
  }, { larguras: touch ? [page.viewportSize()!.width] : [1920, 1366, 1280], redimensionar: !touch });
});
