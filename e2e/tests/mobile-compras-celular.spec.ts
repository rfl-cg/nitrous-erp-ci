// CEL-10: compras, página da compra, nova compra em etapas, cotações, conferência de XML,
// sugestão de compra, devolução e permissões no celular (360 px e 390 px, claro e escuro).
import { expect, test } from "@playwright/test";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { escolherOpcaoToque } from "./helpers/campos";
import { entrar, SENHA } from "./helpers/empresa";
import { conferirErroDeLista } from "./helpers/erro-lista";
import { aplicarTema, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// nfe:ok XML mínimo de compra (2 itens sem cadastro e 1 duplicata) para conferir vínculo, cadastro e uso/consumo no celular
const NFE_CEL10 = `<?xml version="1.0" encoding="UTF-8"?>
<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe29261104221987000125550010000771011000771011" versao="4.00">
<ide><nNF>77101</nNF><dhEmi>${DIA_FISCAL}T10:00:00-03:00</dhEmi></ide>
<emit><CNPJ>04221987000125</CNPJ><xNome>DISTRIBUIDORA CELULAR LTDA</xNome><xFant>CELULAR DIST</xFant><IE>203887769</IE></emit>
<det nItem="1"><prod><cProd>CEL-01</cProd><cEAN>SEM GTIN</cEAN><xProd>CAIXA ORGANIZADORA 50L TRANSPARENTE</xProd><NCM>39249000</NCM><uCom>CX</uCom><qCom>3.0000</qCom><vUnCom>40.0000</vUnCom><vProd>120.00</vProd></prod><imposto></imposto></det>
<det nItem="2"><prod><cProd>CEL-02</cProd><cEAN>SEM GTIN</cEAN><xProd>LIMPADOR MULTIUSO 1L</xProd><NCM>34022000</NCM><uCom>UN</uCom><qCom>5</qCom><vUnCom>8.00</vUnCom><vProd>40.00</vProd></prod><imposto></imposto></det>
<total><ICMSTot><vFrete>0.00</vFrete><vDesc>0.00</vDesc><vNF>160.00</vNF></ICMSTot></total>
<cobr><dup><nDup>001</nDup><dVenc>2026-12-06</dVenc><vDup>160.00</vDup></dup></cobr>
</infNFe></NFe></nfeProc>`;

const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

test("compras no celular: lista, filtros, URL, página da compra, voltar, erro, sem rede e pior caso", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "CEL-10: vista exclusiva do celular");
  test.setTimeout(TEMPO.fluxoMuitoLongo);

  const api = await empresaPorApi(request, { prefixo: "cel10lista", empresa: "Celular Compras E2E", nome: "Dono Compras", base }, info);
  const lojas = await api.get("/lojas");
  const filial = await api.post("/lojas", { nome: "Filial Centro" });
  const unidades = await api.get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  const prod = await api.post("/produtos", {
    nome: "Cabo de cobre flexível 2,5 mm rolo com 100 metros antichama",
    unidade_id: un.id,
    custo: "100,00",
    despesas_acessorias: "0",
    lojas: [{ loja_id: lojas[0].id, minimo: "10", maximo: "30", atual: "2" }],
  });
  const foto = await request.post(`${base}/v1/produtos/${prod.id}/fotos`, { headers: api.cabecalho, multipart: { arquivo: { name: "cabo.png", mimeType: "image/png", buffer: PNG } } });
  expect(foto.ok(), await foto.text()).toBeTruthy();
  const fornLongo = await api.post("/fornecedores", {
    tipo_pessoa: "PJ",
    nome: "Distribuidora Atacadista Internacional de Materiais Elétricos e Hidráulicos Ltda ME",
    razao_social: "Distribuidora Atacadista Internacional de Materiais Elétricos e Hidráulicos Ltda ME",
    documento: "04221987000125",
    email: "longo@nitrous.test",
  });
  const fornCurto = await api.post("/fornecedores", {
    tipo_pessoa: "PJ",
    nome: "Atacado Sul",
    razao_social: "Atacado Sul Ltda",
    documento: "11444777000161",
    email: "sul@nitrous.test",
  });
  const sits = await api.get("/situacoes-compra");

  // Compra 1: grande valor + nome longo + recebimento parcial
  const compra1 = await api.post("/compras-produtos", {
    fornecedor_id: fornLongo.id,
    data_emissao: DIA_FISCAL,
    situacao_id: sits[0].id,
    itens: [{ item_id: prod.id, quantidade: "10", custo_unit: "123456,789" }],
  });
  await api.post(`/compras-produtos/${compra1.id}/recebimentos`, {
    itens: [{ ordem: 1, quantidade: "4" }],
  });
  // Compra 2: outra compra para busca, filtro e seleção
  await api.post("/compras-produtos", {
    fornecedor_id: fornCurto.id,
    data_emissao: DIA_FISCAL,
    situacao_id: sits[0].id,
    itens: [{ item_id: prod.id, quantidade: "2", custo_unit: "50,00" }],
  });

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);

  // Erro da API e estado sem conexão (antes de carregar os dados)
  await conferirErroDeLista(
    page,
    {
      nome: "lista de compras",
      url: "/estoque/compras-produtos",
      api: /\/v1\/compras-produtos(\?|$)/,
      depois: (p) => p.getByTestId("linha-compra").first(),
      confere: "primeiro",
    },
    { toque: true },
  );
  // sem rede a lista do celular mostra o quadro «Sem conexão» (o mesmo de vendas); com a rede de volta, carrega
  const compras = /\/v1\/compras-produtos(\?|$)/;
  await page.route(compras, (rota) => rota.abort("internetdisconnected"));
  await page.goto("/estoque/compras-produtos");
  await expect(page.getByText("Sem conexão com a internet")).toBeVisible({ timeout: 15_000 });
  await expect(page.getByRole("alert").filter({ hasText: "Não foi possível carregar" })).toHaveCount(0);
  await page.unroute(compras);
  await page.getByRole("button", { name: "Tentar novamente", exact: true }).click();
  await expect(page.getByTestId("linha-compra").first()).toBeVisible();

  // Lista agrupada por data com contagem descritiva e total no claro e escuro
  await page.goto("/estoque/compras-produtos");
  await expect(page.getByTestId("lista-compras-celular")).toBeVisible();
  await expect(page.getByText("Total de 2 compras")).toBeVisible();
  await expect(page.getByTestId("linha-compra")).toHaveCount(2);
  await expect(page.getByText(/Compra nº\s+1/)).toBeVisible();
  await expect(page.locator("body")).not.toContainText("NaN");
  for (const tema of ["light", "dark"] as const) {
    await aplicarTema(page, tema);
    await verificaLayout(page);
    await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
  }
  await aplicarTema(page, "light");

  // Texto em 200 % sem rolagem lateral nem corte
  await page.evaluate(() => {
    document.documentElement.style.fontSize = "200%";
  });
  await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
  await page.evaluate(() => {
    document.documentElement.style.fontSize = "";
  });

  // Parâmetros na URL (?de=&ate=&loja=…) funcionam no celular
  await page.goto(`/estoque/compras-produtos?de=${DIA_FISCAL}&ate=${DIA_FISCAL}&loja=${filial.id}`);
  await expect(page.getByTestId("linha-compra")).toHaveCount(0);
  await page.goto(`/estoque/compras-produtos?de=${DIA_FISCAL}&ate=${DIA_FISCAL}&loja=${lojas[0].id}`);
  await expect(page.getByTestId("linha-compra")).toHaveCount(2);

  // Folha de filtros + busca
  await page.getByRole("searchbox", { name: "Fornecedor, número ou nº da NF-e" }).fill("Atacado Sul");
  await expect(page.getByTestId("linha-compra")).toHaveCount(1);
  await page.getByRole("searchbox", { name: "Fornecedor, número ou nº da NF-e" }).fill("");
  await expect(page.getByTestId("linha-compra")).toHaveCount(2);

  // Página da compra: recebida parcialmente + uma ação principal + pilha do voltar (folha -> página -> lista)
  await page.getByTestId("linha-compra").filter({ hasText: "Distribuidora Atacadista" }).click();
  await expect(page.getByTestId("compra-pagina-celular")).toBeVisible();
  await expect(page.getByRole("heading", { name: /Compra nº\s+1/ })).toBeVisible();
  await expect(page.getByText("Recebida parcialmente")).toBeVisible();
  await expect(page.getByTestId("receber-compra")).toBeVisible();
  await expect(page.locator("body")).not.toContainText("NaN");
  for (const tema of ["light", "dark"] as const) {
    await aplicarTema(page, tema);
    await verificaLayout(page);
    await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
  }
  await aplicarTema(page, "light");

  // a foto do produto amplia na linha do item
  await page.getByRole("button", { name: /^Ampliar a foto de Cabo de cobre/ }).click();
  await expect(page.getByTestId("visor-foto")).toBeVisible();
  await page.getByTestId("visor-foto-fechar").click();
  await expect(page.getByTestId("visor-foto")).toHaveCount(0);

  // Voltar do aparelho: fecha folha Mais ações -> fecha página -> volta à lista sem laço
  await page.getByRole("button", { name: "Mais ações" }).click();
  await expect(page.getByRole("button", { name: "Agendar tarefa", exact: true })).toBeVisible();
  await page.goBack();
  await expect(page.getByRole("button", { name: "Agendar tarefa", exact: true })).toHaveCount(0);
  await expect(page.getByTestId("compra-pagina-celular")).toBeVisible();
  await page.goBack();
  await expect(page.getByTestId("compra-pagina-celular")).toHaveCount(0);
  await expect(page.getByTestId("lista-compras-celular")).toBeVisible();
});

test("nova compra em etapas no celular + proteção contra duplo toque", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "CEL-10: vista exclusiva do celular");
  test.setTimeout(TEMPO.fluxoLongo);

  const api = await empresaPorApi(request, { prefixo: "cel10nova", empresa: "Nova Compra Cel E2E", nome: "Dono Nova", base }, info);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  await api.post("/produtos", {
    nome: "Óleo de soja 900 ml",
    unidade_id: un.id,
    custo: "6,50",
    despesas_acessorias: "0",
    fator_compra: "20",
    lojas: [{ loja_id: lojas[0].id, minimo: "10", maximo: "100", atual: "5" }],
  });
  await api.post("/fornecedores", {
    tipo_pessoa: "PJ",
    nome: "Distribuidora Alimentos",
    razao_social: "Distribuidora Alimentos Ltda",
    documento: "04221987000125",
    email: "alimentos@nitrous.test",
  });

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/estoque/compras-produtos/nova");
  await expect(page.getByTestId("compra-form-celular")).toBeVisible();

  // Etapa 1: bloqueia sem fornecedor
  await expect(page.getByRole("button", { name: "Selecione o fornecedor" })).toBeVisible();
  await escolherOpcaoToque(page, true, "Fornecedor", "Distribuidora Alimentos", /Distribuidora Alimentos/);
  await page.getByRole("button", { name: "Continuar", exact: true }).click();

  // Etapa 2: bloqueia sem item; adiciona produto e marca embalagem
  await expect(page.getByRole("button", { name: "Adicione um item" })).toBeVisible();
  await escolherOpcaoToque(page, true, "Buscar produto por nome, código ou leitor", "Óleo", /Óleo de soja/);
  await page.getByLabel("Quantidade de Óleo de soja 900 ml").fill("2");
  await page.getByRole("checkbox", { name: /Por embalagem/ }).check();
  await page.getByRole("button", { name: "Continuar", exact: true }).click();

  // Etapa 3: pagamento
  await page.getByLabel("Valor do frete").fill("15,00");
  await page.getByRole("button", { name: "Continuar", exact: true }).click();

  // Etapa 4: revisão e proteção contra duplo toque (apenas 1 POST enviado)
  await expect(page.getByTestId("total-compra")).toBeVisible();
  await expect(page.locator("body")).not.toContainText("NaN");
  let envios = 0;
  await page.route("**/v1/compras-produtos", async (route) => {
    if (route.request().method() === "POST") {
      envios++;
      await new Promise((r) => setTimeout(r, 250));
    }
    await route.continue();
  });
  const botaoSalvar = page.getByTestId("salvar-compra");
  await Promise.all([
    botaoSalvar.click(),
    botaoSalvar.click({ force: true }),
  ]);
  await expect(page).toHaveURL(/\/estoque\/compras-produtos$/);
  expect(envios).toBe(1);
});

test("cotação comparativa no celular + página pública + XML + permissões", async ({ page, request, browser }, info) => {
  test.skip(!perfil(info).celular, "CEL-10: vista exclusiva do celular");
  test.setTimeout(TEMPO.fluxoMuitoLongo);

  const sufixo = `${Date.now().toString(36)}.${info.project.name}`;
  const api = await empresaPorApi(request, { prefixo: "cel10cot", empresa: "Cotação Cel E2E", nome: "Dono Cotação", base }, info);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  const prodA = await api.post("/produtos", { nome: "Café torrado 500 g", unidade_id: un.id, custo: "12,00", lojas: [{ loja_id: lojas[0].id, atual: "5" }] });
  const prodB = await api.post("/produtos", { nome: "Açúcar cristal 1 kg", unidade_id: un.id, custo: "4,00", lojas: [{ loja_id: lojas[0].id, atual: "5" }] });
  const forn1 = await api.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Atacado Alfa", documento: "04221987000125", email: "alfa@nitrous.test" });
  const forn2 = await api.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Atacado Beta", documento: "11444777000161", email: "beta@nitrous.test" });

  // Cotação com 2 fornecedores e 2 itens; ambos respondem pela página pública
  const cot = await api.post("/cotacoes", {
    data: DIA_FISCAL,
    fornecedores: [
      { fornecedor_id: forn1.id, email: "alfa@nitrous.test" },
      { fornecedor_id: forn2.id, email: "beta@nitrous.test" },
    ],
    itens: [
      { item_id: prodA.id, quantidade: "10" },
      { item_id: prodB.id, quantidade: "20" },
    ],
  });
  const detCot = await api.get(`/cotacoes/${cot.id}`);
  for (const [nome, pA, pB] of [["Atacado Alfa", "11,00", "4,50"], ["Atacado Beta", "12,50", "3,80"]] as const) {
    const f = detCot.fornecedores.find((x: { fornecedor_nome: string }) => x.fornecedor_nome === nome);
    const ctxPub = await contextoDoPerfil(browser, info);
    try {
      const pub = await ctxPub.newPage();
      await pub.goto(new URL(f.link).pathname);
      await semRolagemLateral(pub, { referencia: "dispositivo", tolerancia: 1 });
      await pub.getByLabel("Preço de Café torrado 500 g").fill(pA);
      await pub.getByLabel("Preço de Açúcar cristal 1 kg").fill(pB);
      await pub.getByTestId("enviar-resposta").click();
      await expect(pub.getByTestId("resposta-ok")).toBeVisible();
    } finally {
      await ctxPub.close();
    }
  }

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);

  // Comparativo da cotação no celular (360/390 px): alternar vencedor e gerar compras pelo melhor preço
  await page.goto(`/estoque/cotacoes/${cot.id}`);
  await expect(page.getByTestId("cotacao-ver-celular")).toBeVisible();
  await expect(page.getByTestId("comparativo")).toContainText("Menor preço");
  await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
  // Selecionar um fornecedor específico atualiza o rodapé; voltar para «Melhor preço por item» e gerar
  await page.getByRole("button", { name: "Atacado Alfa", exact: true }).click();
  await page.getByRole("button", { name: "Melhor preço por item", exact: true }).click();
  await page.getByTestId("gerar-melhor").click();
  await expect(page).toHaveURL(/\/estoque\/compras-produtos$/);

  // Importar XML no celular: vincular item existente, cadastrar novo e confirmar
  await page.getByTestId("arquivo-xml").setInputFiles({ name: "cel10.xml", mimeType: "text/xml", buffer: Buffer.from(NFE_CEL10) });
  await expect(page.getByTestId("compra-xml-celular")).toBeVisible();
  await expect(page.getByText("2 itens da nota sem produto no cadastro")).toBeVisible();
  await page.getByTestId("xml-vincular").first().click();
  await page.getByTestId("item-nfe-cadastrar").click();
  await page.getByTestId("xml-vincular").first().click();
  await page.getByTestId("item-nfe-ignorar").click();
  await expect(page.getByText(/(item|itens) da nota sem produto no cadastro/)).toHaveCount(0);
  await expect(page.getByRole("list", { name: "Produtos vinculados" })).toContainText(/R\$\s*40,00/);
  await expect(page.getByRole("list", { name: "Produtos vinculados" })).toContainText(/R\$\s*120,00/);
  await expect(page.locator("body")).not.toContainText("NaN");
  await page.getByTestId("salvar-compra").click();
  await expect(page.getByText(/Compra nº \d+ salva/)).toBeVisible();

  // Permissões e valores ocultos (conferência cega na loja + operador sem criar/editar/excluir)
  const sits = await api.get("/situacoes-compra");
  await api.post("/compras-produtos", {
    fornecedor_id: forn1.id,
    data_emissao: DIA_FISCAL,
    situacao_id: sits[0].id,
    itens: [{ item_id: prodA.id, quantidade: "5", custo_unit: "12,00" }],
  });
  const cfgEst = await api.get("/estoque/configuracoes");
  await api.put("/estoque/configuracoes", { ...cfgEst, conferencia_cega_lojas: [lojas[0].id] });
  const grupo = await api.post("/grupos-acesso", {
    nome: "Leitor compras sem custo",
    permissoes: ["estoque.compras.ver", "estoque.cotacoes.ver"],
  });
  const emailOp = `op.cel10.${sufixo}@nitrous.test`;
  await api.post("/funcionarios", {
    nome: "Operador Sem Custo",
    email: emailOp,
    lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA },
  });

  const ctxOp = await contextoDoPerfil(browser, info);
  try {
    const op = await ctxOp.newPage();
    await op.clock.setFixedTime(MEIO_DIA_FISCAL);
    await entrar(op, emailOp, { exato: true, aguardarSaida: true });
    await op.goto("/estoque/compras-produtos");
    await expect(op.getByTestId("lista-compras-celular")).toBeVisible();
    await expect(op.getByText("Valores ocultos")).toBeVisible();
    await expect(op.locator("body")).not.toContainText("NaN");
    await expect(op.getByTestId("nova-compra")).toHaveCount(0);
    await op.getByTestId("linha-compra").first().click();
    await expect(op.getByTestId("compra-pagina-celular")).toBeVisible();
    await expect(op.locator("body")).not.toContainText("NaN");
    await expect(op.getByTestId("enviar-ao-fornecedor")).toHaveCount(0);
    await expect(op.getByTestId("receber-compra")).toHaveCount(0);
  } finally {
    await ctxOp.close();
  }
});

test("devolução, reenvio de cotação e conferência do XML: nada se perde nem sai sem confirmação", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "CEL-10: vista exclusiva do celular");
  test.setTimeout(TEMPO.fluxoMuitoLongo);

  const api = await empresaPorApi(request, { prefixo: "cel10fix", empresa: "Acertos Compras E2E", nome: "Dono Acertos", base }, info);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  // o nome é o do item 2 da nota: o vínculo pelo nome é automático
  await api.post("/produtos", {
    nome: "LIMPADOR MULTIUSO 1L",
    unidade_id: un.id,
    custo: "8,00",
    lojas: [{ loja_id: lojas[0].id, atual: "0" }],
    controle_lote: { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true },
  });
  const esponja = await api.post("/produtos", { nome: "Esponja devolvida", unidade_id: un.id, custo: "5,00", lojas: [{ loja_id: lojas[0].id, atual: "5" }] });
  const forn = await api.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Distribuidora Celular", documento: "04221987000125", email: "lote@nitrous.test" });
  const sits = await api.get("/situacoes-compra");
  const comEntrada = sits.find((s: { lancamento: string }) => s.lancamento === "estoque" || s.lancamento === "estoque_financeiro");
  await api.post("/compras-produtos", {
    fornecedor_id: forn.id,
    data_emissao: DIA_FISCAL,
    situacao_id: comEntrada.id,
    itens: [{ item_id: esponja.id, quantidade: "10", custo_unit: "5,00" }],
  });
  const cot = await api.post("/cotacoes", {
    data: DIA_FISCAL,
    fornecedores: [{ fornecedor_id: forn.id, email: "lote@nitrous.test" }],
    itens: [{ item_id: esponja.id, quantidade: "3" }],
  });
  await api.post(`/cotacoes/${cot.id}/enviar`, {});

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);

  // Devolução ao fornecedor: fechar com quantidade digitada pergunta antes; «Continuar editando» mantém o que foi digitado
  await page.goto("/estoque/compras-produtos");
  await page.getByTestId("linha-compra").first().click();
  await expect(page.getByTestId("compra-pagina-celular")).toBeVisible();
  await page.getByTestId("devolver-ao-fornecedor").click();
  const quantidade = page.getByLabel("Quantidade a devolver de Esponja devolvida");
  await quantidade.fill("2");
  const continuarEditando = page.getByRole("button", { name: "Continuar editando", exact: true });
  await page.goBack();
  await continuarEditando.click();
  await expect(continuarEditando).toHaveCount(0);
  await expect(quantidade).toHaveValue("2");
  await page.getByRole("dialog", { name: /Devolver ao fornecedor/ }).getByRole("button", { name: "Fechar", exact: true }).click();
  await page.getByRole("button", { name: "Sair sem salvar", exact: true }).click();
  await expect(quantidade).toHaveCount(0);
  await expect(page.getByTestId("compra-pagina-celular")).toBeVisible();
  await page.goBack(); // sem entrada sobrando no histórico: um «voltar» leva à lista
  await expect(page.getByTestId("compra-pagina-celular")).toHaveCount(0);
  await expect(page.getByTestId("lista-compras-celular")).toBeVisible();

  // Cotação já enviada: reenviar pede confirmação nos dois caminhos; «Cancelar» não envia nada
  let envios = 0;
  page.on("request", (r) => {
    if (r.method() === "POST" && /\/v1\/cotacoes\/[^/]+\/enviar$/.test(new URL(r.url()).pathname)) envios++;
  });
  await page.goto(`/estoque/cotacoes/${cot.id}`);
  const pergunta = page.getByRole("dialog", { name: "Reenviar a cotação aos fornecedores?" });
  await page.getByTestId("reenviar").click();
  await pergunta.getByRole("button", { name: "Cancelar", exact: true }).click();
  await expect(pergunta).toHaveCount(0);
  await page.getByRole("button", { name: "Mais ações" }).click();
  await page.getByRole("dialog", { name: "Mais ações" }).getByRole("button", { name: "Reenviar aos fornecedores", exact: true }).click();
  await pergunta.getByRole("button", { name: "Cancelar", exact: true }).click();
  await expect(pergunta).toHaveCount(0);
  expect(envios).toBe(0);
  await page.getByTestId("reenviar").click();
  await pergunta.getByRole("button", { name: "Reenviar cotação", exact: true }).click();
  await expect(page.getByText(/Enviada para 1 fornecedor|Envio de e-mail desativado/)).toBeVisible();
  expect(envios).toBe(1);

  // Conferência do XML: o «voltar» de «Editar todos os campos» retorna à conferência com o que foi digitado
  await page.goto("/estoque/compras-produtos");
  await expect(page.getByTestId("lista-compras-celular")).toBeVisible();
  const nota = NFE_CEL10.replace(/<det nItem="1">.*<\/det>\n/, "").replaceAll("160.00", "40.00");
  await page.getByTestId("arquivo-xml").setInputFiles({ name: "lote.xml", mimeType: "text/xml", buffer: Buffer.from(nota) });
  const conferencia = page.getByTestId("compra-xml-celular");
  await expect(conferencia).toBeVisible();
  await page.getByRole("button", { name: "Editar todos os campos" }).click();
  await page.getByLabel("Número da NF-e").fill("99001");
  await page.goBack();
  await expect(conferencia).toBeVisible();
  await expect(page.getByRole("heading", { name: /Nota nº\s+99001/ })).toBeVisible();

  // Produto com controle de lote registrado sem o lote: abre o item com o erro à vista e marca o item na lista
  await page.getByText("Situação, data e observações", { exact: true }).click();
  await page.getByLabel("Situação", { exact: true }).selectOption(comEntrada.id);
  await page.getByText("Situação, data e observações", { exact: true }).click();
  await page.getByTestId("salvar-compra").click();
  const item = page.getByRole("dialog", { name: /LIMPADOR MULTIUSO 1L/ });
  await expect(item.getByText("Informe o lote.")).toBeVisible();
  await item.getByRole("button", { name: "Fechar", exact: true }).click();
  await expect(item).toHaveCount(0);
  await expect(page.getByRole("list", { name: "Produtos vinculados" })).toContainText("Informe o lote.");
});
