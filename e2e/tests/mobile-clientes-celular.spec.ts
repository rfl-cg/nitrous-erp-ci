import { expect, test } from "@playwright/test";
import { hoje } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { aplicarTema, medirLayout, semRolagemLateral } from "./helpers/layout";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";
import { adicionarAoPedido, escolherClienteCelular } from "./helpers/pedido-passos";
import { respostaProblema } from "./helpers/falhar-rota";

// CEL-04: clientes no celular — lista em ordem de agenda, ficha, cadastro em etapas, edição por partes e carteira sem sinal.
// Só a casca do celular tem estas telas; nos outros tamanhos o caminho é o das telas de sempre.

test("clientes no celular: agenda, busca, ficha, novo em etapas, edição e sem sinal", async ({ page, context }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("cel04", info);
  await cadastrarEmpresa(page, "Clientes CEL04", email, { nome: "Admin CEL04" });
  test.skip(!(await ehCelular(page)), "telas próprias do celular");
  const { post } = await apiLogada(page.request, email);
  const ana = await post("/clientes", { tipo_pessoa: "PF", nome: "Ana Souza Mercearia", documento: "52998224725", celular: "27999991234", limite_credito: "1000.00", enderecos: [{ principal: true, logradouro: "Rua das Acácias", numero: "120", bairro: "Centro", cidade: "Vitória", uf: "ES" }] });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Bruno Atacado com um nome muito comprido para conferir o corte da linha no celular", documento: "12345678909" });

  // lista em ordem de agenda, com as letras e o índice
  await page.goto("/cadastros/clientes");
  const lista = page.getByTestId("lista-celular");
  await expect(lista.getByRole("heading", { name: "Clientes", level: 1 })).toBeVisible();
  await expect(lista.getByRole("heading", { name: "A", exact: true })).toBeVisible();
  await expect(lista.getByRole("heading", { name: "B", exact: true })).toBeVisible();
  await expect(lista.getByRole("link", { name: /Ana Souza Mercearia/ })).toBeVisible();
  await expect(page.locator(".top.cs-topo")).toBeHidden(); // a tela tem o próprio topo
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    const ruins = await medirLayout(page, { navegacao: ".cel-topo, .cel-pilulas", minimo: 44 });
    expect(ruins, ruins.join(" | ")).toEqual([]);
    await semRolagemLateral(page);
  }
  await aplicarTema(page, "light");

  // busca tolerante, sem acento
  const busca = lista.getByRole("searchbox", { name: "Nome, telefone ou CNPJ" });
  await busca.fill("acacias");
  await busca.fill("souza");
  await expect(lista.getByRole("link", { name: /Ana Souza/ })).toBeVisible();
  await expect(lista.getByRole("link", { name: /Bruno Atacado/ })).toHaveCount(0);
  await busca.fill("");

  // ficha: contato, situação financeira, vender e os registros
  await lista.getByRole("link", { name: /Ana Souza Mercearia/ }).click();
  await expect(page).toHaveURL(new RegExp(`/cadastros/clientes/${ana.id}$`));
  await expect(page.getByRole("heading", { name: "Ana Souza Mercearia", level: 1 })).toBeVisible();
  await expect(page.getByRole("link", { name: "WhatsApp" })).toHaveAttribute("href", /wa\.me\/5527999991234/);
  await expect(page.getByRole("link", { name: "Ligar" })).toHaveAttribute("href", "tel:27999991234");
  await expect(page.getByRole("link", { name: "Rota" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Situação financeira" })).toBeVisible();
  await expect(page.getByText(/Limite de R\$\s1\.000,00/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Vender" })).toBeVisible();
  await semRolagemLateral(page);
  await page.getByTestId("registro-eventos").getByRole("button").click();
  await expect(page.getByRole("heading", { name: "Eventos", level: 1 })).toBeVisible();
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect(page.getByRole("heading", { name: "Ana Souza Mercearia", level: 1 })).toBeVisible();

  // edição por partes: o que se digita numa parte não se perde ao trocar
  await page.getByRole("button", { name: "Editar" }).click();
  await expect(page.getByRole("heading", { name: "Editar cliente", level: 1 })).toBeVisible();
  await page.getByRole("tab", { name: "Endereços" }).click();
  await page.getByLabel("Complemento", { exact: true }).fill("Loja 2");
  await page.getByRole("tab", { name: "Dados gerais" }).click();
  await page.getByRole("tab", { name: "Endereços" }).click();
  await expect(page.getByLabel("Complemento", { exact: true })).toHaveValue("Loja 2");
  await page.getByRole("button", { name: "Salvar cliente" }).click();
  await expect(page.getByText("Cliente atualizado")).toBeVisible();
  await expect(page.getByText(/Loja 2/)).toBeVisible();

  // o número do CNPJ cabe inteiro no campo
  const empresa = await post("/clientes", { tipo_pessoa: "PJ", nome: "Comercial Serra", documento: "11444777000161" });
  await page.goto(`/cadastros/clientes/${empresa.id}/editar`);
  const cnpj = page.getByTestId("documento");
  await expect(cnpj).toHaveValue("11.444.777/0001-61");
  expect(await cnpj.evaluate((el: HTMLInputElement) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);

  // novo em três etapas, com o documento repetido avisado
  await page.goto("/cadastros/clientes/novo");
  await expect(page.getByText("Etapa 1 de 3")).toBeVisible();
  await page.getByTestId("etapa-documento").fill("52998224725");
  await expect(page.getByTestId("etapa-duplicado")).toContainText("Ana Souza Mercearia");
  await expect(page.getByRole("button", { name: "Documento já cadastrado" })).toBeVisible();
  await page.getByRole("button", { name: "Usar outro documento" }).click();
  await page.getByRole("button", { name: "Continuar sem documento" }).click();
  await page.getByRole("button", { name: "Continuar", exact: true }).click();
  await expect(page.getByText("Etapa 2 de 3")).toBeVisible();
  await page.getByRole("button", { name: "Informe o nome" }).click();
  await page.getByTestId("nome").fill("Carla Nova Cliente");
  await page.getByRole("button", { name: "Continuar", exact: true }).click();
  await expect(page.getByTestId("revisao")).toContainText("Carla Nova Cliente");
  await page.getByRole("button", { name: "Salvar cliente" }).click();
  await expect(page.getByRole("heading", { name: "Carla Nova Cliente", level: 1 })).toBeVisible();

  // fornecedores: a mesma lista, por parâmetro
  await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Distribuidora Norte", documento: "11222333000181" });
  await page.goto("/cadastros/fornecedores");
  await expect(lista.getByRole("heading", { name: "Fornecedores", level: 1 })).toBeVisible();
  await expect(lista.getByRole("link", { name: /Distribuidora Norte/ })).toBeVisible();
  await semRolagemLateral(page);

  // sem sinal: a busca passa a ser nos clientes salvos no aparelho
  await page.goto("/campo");
  await expect(page.getByTestId("campo-catalogo")).toBeVisible();
  await page.goto("/campo/clientes");
  await expect(lista.getByRole("link", { name: /Ana Souza Mercearia/ })).toBeVisible();
  await context.setOffline(true);
  await expect(page.getByText(/clientes salvos neste aparelho/)).toBeVisible();
  await lista.getByRole("searchbox", { name: "Nome, telefone ou CNPJ" }).fill("carla");
  await expect(lista.getByText("Carla Nova Cliente")).toBeVisible();
  await context.setOffline(false);
});

// Os achados da revisão do CEL-04: voltar sem círculo, crédito da conta do servidor, busca e exportação com as pílulas, um envio
// por toque, a falha de rede com «Tentar novamente» e a visão salva.
test("clientes no celular: voltar, crédito, pílulas, um envio por toque, falha de rede e visão salva", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("cel04rev", info);
  await cadastrarEmpresa(page, "Revisão CEL04", email, { nome: "Admin Revisão" });
  test.skip(!(await ehCelular(page)), "telas próprias do celular");
  const { get, post, chamar } = await apiLogada(page.request, email, { verificarGet: true });
  const ana = await post("/clientes", { tipo_pessoa: "PF", nome: "Ana Souza Mercearia", documento: "52998224725", limite_credito: "1000.00" });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Bruno Atacado", documento: "12345678909" });
  // uma venda aprovada (baixa o estoque, sem financeiro) de R$ 800,00: não é dívida, mas ocupa o limite
  const loja = (await get("/lojas"))[0].id as string;
  const produto = (await post("/produtos", { nome: "Café em grão", custo: "10,00", lojas: [{ loja_id: loja, atual: "50" }] })).id as string;
  const aprovada = (await post("/situacoes-pedido/venda", { nome: "Aprovada", cor: "azul", lanca_estoque: true })).id as string;
  const forma = ((await get("/formas-pagamento")) as { id: string; nome: string }[]).find((f) => /boleto/i.test(f.nome))!.id;
  await post("/vendas", { cliente_id: ana.id, data: "2026-11-09", situacao_id: aprovada, itens: [{ item_id: produto, quantidade: "1", valor_unit: "800,00" }], parcelas: [{ vencimento: "2099-01-10", valor: "800,00", forma_id: forma }] });
  const vendedor = (await get("/auth/me")).funcionario_id as string;
  expect(vendedor).toBeTruthy();
  // data-real: a parada de hoje é o que põe a pílula «Próximas visitas» na lista
  await post("/rotas-visita", { vendedor_id: vendedor, data: hoje(), nome: "Centro", paradas: [{ cliente_id: ana.id }] });

  const lista = page.getByTestId("lista-celular");
  const naLista = async () => {
    await expect(page).toHaveURL(/\/cadastros\/clientes$/);
    await expect(lista.getByRole("heading", { name: "Clientes", level: 1 })).toBeVisible();
  };
  const voltar = () => page.getByRole("button", { name: "Voltar" }).click();
  const fichaDaAna = page.getByRole("heading", { name: "Ana Souza Mercearia", level: 1 });
  await page.goto("/cadastros/clientes");

  // ficha: o crédito disponível desconta a venda aprovada
  await lista.getByRole("link", { name: /Ana Souza/ }).click();
  await expect(page.getByTestId("credito-disponivel")).toHaveText(/R\$\s200,00/);
  await expect(page.getByText(/Limite de R\$\s1\.000,00 · em uso R\$\s800,00/)).toBeVisible();

  // editar e salvar volta à ficha; a seta seguinte volta à lista, sem retornar ao formulário
  await page.getByRole("button", { name: "Editar" }).click();
  await page.getByRole("button", { name: "Salvar cliente" }).click();
  await expect(page.getByText("Cliente atualizado")).toBeVisible();
  await expect(fichaDaAna).toBeVisible();
  await voltar();
  await naLista();
  // e a seta do formulário, sem salvar, também não empilha
  await lista.getByRole("link", { name: /Ana Souza/ }).click();
  await page.getByRole("button", { name: "Editar" }).click();
  await voltar();
  await expect(fichaDaAna).toBeVisible();
  await voltar();
  await naLista();

  // cadastro novo nas três etapas: a seta da ficha criada volta à lista, não ao formulário em branco
  await page.getByRole("button", { name: "Novo cliente" }).first().click();
  await page.getByRole("button", { name: "Continuar sem documento" }).click();
  await page.getByRole("button", { name: "Continuar", exact: true }).click();
  await page.getByTestId("nome").fill("Carla Nova Cliente");
  await page.getByRole("button", { name: "Continuar", exact: true }).click();
  await page.getByRole("button", { name: "Salvar cliente" }).click();
  await expect(page.getByRole("heading", { name: "Carla Nova Cliente", level: 1 })).toBeVisible();
  await voltar();
  await naLista();

  // dois toques seguidos enviam um cadastro só
  let envios = 0;
  page.on("request", (r) => {
    if (r.method() === "POST" && new URL(r.url()).pathname === "/v1/clientes") envios++;
  });
  await page.goto("/cadastros/clientes/novo?completo=1");
  await page.getByTestId("nome").fill("Duda Toque Duplo");
  await page.getByRole("button", { name: "Salvar e novo" }).evaluate((b: HTMLButtonElement) => {
    b.click();
    b.click();
  });
  await expect(page.getByText("Cliente cadastrado")).toBeVisible();
  await expect(page.getByTestId("nome")).toHaveValue("");
  expect(envios).toBe(1);

  // «Próximas visitas»: digitar um nome busca de verdade e sai da pílula; dela não se exporta
  await page.goto("/cadastros/clientes");
  const proximas = lista.getByRole("button", { name: /Próximas visitas/ });
  await proximas.click();
  await expect(lista.getByRole("link", { name: /Ana Souza/ })).toBeVisible();
  await expect(lista.getByRole("link", { name: /Bruno Atacado/ })).toHaveCount(0);
  await page.getByRole("button", { name: "Mais ações", exact: true }).click();
  await expect(page.getByRole("button", { name: "Selecionar", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Exportar CSV" })).toHaveCount(0);
  await page.keyboard.press("Escape");
  const busca = lista.getByRole("searchbox", { name: "Nome, telefone ou CNPJ" });
  await busca.fill("Bruno");
  await expect(lista.getByRole("link", { name: /Bruno Atacado/ })).toBeVisible();
  await expect(lista.getByRole("link", { name: /Ana Souza/ })).toHaveCount(0);
  await expect(proximas).toHaveAttribute("aria-pressed", "false");
  await busca.fill("");

  // a exportação leva a pílula
  await lista.getByRole("button", { name: /Sem compras há 30 dias/ }).click();
  await page.getByRole("button", { name: "Mais ações", exact: true }).click();
  const pedido = page.waitForRequest((r) => r.url().includes("/clientes/exportar?"));
  await page.getByRole("button", { name: "Exportar CSV" }).click();
  expect((await pedido).url()).toContain("sem_compra_dias=30");

  // visão padrão: voltar da ficha mantém a busca, e «Atualizar» guarda as colunas da visão
  await post("/eu/visoes", { tela: "clientes", nome: "Minha visão", compartilhada: false, config: { filtros: {}, colunas: ["codigo"] } });
  await page.goto("/cadastros/clientes");
  await page.getByTestId("visoes-botao").click();
  await page.getByRole("button", { name: /Abrir «Minha visão» por padrão/ }).click();
  await expect.poll(async () => (await get("/eu/preferencias")).visoes_padrao?.telas?.clientes ?? "").not.toBe("");
  await page.keyboard.press("Escape");
  await page.goto("/cadastros/clientes");
  await expect(page.getByTestId("visoes-botao")).toContainText("Minha visão");
  await busca.fill("souza");
  await lista.getByRole("link", { name: /Ana Souza/ }).click();
  await expect(fichaDaAna).toBeVisible();
  await voltar();
  await expect(busca).toHaveValue("souza");
  await expect(page.getByTestId("visoes-botao")).toContainText("Minha visão");
  await page.getByTestId("visoes-botao").click();
  await page.getByRole("button", { name: "Atualizar «Minha visão»" }).click();
  await expect(page.getByText("Visão atualizada")).toBeVisible();
  const salva = ((await get("/eu/visoes?tela=clientes")) as { id: string; nome: string; config: { colunas: string[]; filtros: Record<string, string> } }[]).find((v) => v.nome === "Minha visão")!;
  expect(salva.config.colunas).toEqual(["codigo"]);
  expect(salva.config.filtros.q).toBe("souza");

  // falha de rede com o aparelho conectado: não é «sem conexão», e há como tentar de novo
  await chamar("DELETE", `/eu/visoes/${salva.id}`);
  await page.route("**/v1/clientes/letras*", (r) => r.abort("failed"));
  await page.goto("/cadastros/clientes");
  await expect(page.getByRole("button", { name: "Tentar novamente" }).first()).toBeVisible({ timeout: TEMPO.fluxo / 4 });
  await expect(page.getByRole("button", { name: "Novo cliente" }).first()).toBeVisible();
  await expect(page.getByText("Sem conexão com a internet")).toHaveCount(0);
  await page.unroute("**/v1/clientes/letras*");
  await page.getByRole("button", { name: "Tentar novamente" }).first().click();
  await expect(lista.getByRole("link", { name: /Ana Souza/ })).toBeVisible();
});

test("clientes no celular: nome em 2 linhas em 360 px, texto a 200 % sem corte nem rolagem e ficha de fornecedor sem rodapé", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("cel04fotos", info);
  await cadastrarEmpresa(page, "Fotos CEL04", email, { nome: "Admin Fotos" });
  test.skip(!(await ehCelular(page)), "telas próprias do celular");
  const { get, post } = await apiLogada(page.request, email, { verificarGet: true });
  const loja = (await get("/lojas"))[0].id as string;
  const produto = (await post("/produtos", { nome: "Café 1 kg", custo: "10,00", lojas: [{ loja_id: loja, atual: "50" }] })).id as string;
  const entregue = (await post("/situacoes-pedido/venda", { nome: "Entregue", cor: "azul", lanca_estoque: true, lanca_financeiro: true })).id as string;
  const forma = ((await get("/formas-pagamento")) as { id: string; nome: string }[]).find((f) => /boleto/i.test(f.nome))!.id;
  await post("/clientes", { tipo_pessoa: "PF", nome: "Ana Souza", documento: "52998224725" });
  const maria = await post("/clientes", { tipo_pessoa: "PF", nome: "Maria das Graças Oliveira Comércio Varejista de Utilidades Domésticas e Presentes" });
  await post("/vendas", { cliente_id: maria.id, data: "2020-01-01", situacao_id: entregue, itens: [{ item_id: produto, quantidade: "1", valor_unit: "123456,78" }], parcelas: [{ vencimento: "2020-01-10", valor: "123456,78", forma_id: forma }] });
  const forn = await post("/fornecedores", { tipo_pessoa: "PF", nome: "Distribuidora Norte", documento: "52998224725" });

  const ampliarTexto = () =>
    page.evaluate(() => {
      const m = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
      for (const [el, px] of m) el.style.fontSize = `${px * 2}px`;
    });

  // lista A–Z: nome longo em 2 linhas com valor à direita sem descer e altura pelo conteúdo
  await page.goto("/cadastros/clientes");
  const lista = page.getByTestId("lista-celular");
  const linhaMaria = lista.locator(".cel-linha", { hasText: /Maria das Graças/ });
  const linhaAna = lista.locator(".cel-linha", { hasText: /Ana Souza/ });
  await expect(linhaMaria).toBeVisible();
  await expect(linhaAna).toBeVisible();
  const medMaria = await linhaMaria.evaluate((li) => {
    const tit = li.querySelector<HTMLElement>(".cel-linha-titulo")!;
    const txt = li.querySelector<HTMLElement>(".cel-linha-texto")!;
    const val = li.querySelector<HTMLElement>(".cel-linha-valor")!;
    const tr = tit.getBoundingClientRect();
    const xr = txt.getBoundingClientRect();
    const vr = val.getBoundingClientRect();
    const lr = li.getBoundingClientRect();
    return { titH: tr.height, fs: parseFloat(getComputedStyle(tit).fontSize), valAoLado: vr.left >= xr.right - 1 && vr.top < xr.bottom, rowH: lr.height };
  });
  const anaH = (await linhaAna.boundingBox())!.height;
  expect(medMaria.titH, "nome longo em 2 linhas").toBeGreaterThan(medMaria.fs * 1.8);
  expect(medMaria.valAoLado, "valor à direita do nome").toBe(true);
  expect(medMaria.rowH, "altura da linha acompanha o conteúdo").toBeGreaterThan(anaH);

  // lista A–Z a 200 %: sem corte de nome nem de iniciais, blocos sem sobreposição e sem rolagem lateral
  await ampliarTexto();
  await expect.poll(async () =>
    page.evaluate(() => {
      const linhas = [...document.querySelectorAll<HTMLElement>(".cel-az .cel-linha")];
      const cortadas = linhas.filter((li) => {
        const lr = li.getBoundingClientRect();
        const cr = li.closest(".cel-cartao")!.getBoundingClientRect();
        const tr = li.querySelector(".cel-linha-titulo")!.getBoundingClientRect();
        const ir = li.querySelector(".cl-ini")!.getBoundingClientRect();
        return lr.bottom > cr.bottom + 1 || tr.bottom > lr.bottom + 1 || ir.bottom > lr.bottom + 1;
      }).length;
      const grupos = [...document.querySelectorAll<HTMLElement>(".cel-az-grupo")].map((g) => g.getBoundingClientRect());
      let sobrepostos = 0;
      for (let i = 1; i < grupos.length; i++) if (grupos[i].top < grupos[i - 1].bottom - 1) sobrepostos++;
      return cortadas + sobrepostos;
    }),
  ).toBe(0);
  await semRolagemLateral(page, { mensagem: "lista A–Z a 200 %" });

  // editar cliente a 200 %: sem rolagem lateral
  await page.goto(`/cadastros/clientes/${maria.id}/editar`);
  await expect(page.getByRole("heading", { name: "Editar cliente", level: 1 })).toBeVisible();
  await expect(page.getByRole("button", { name: "Pedir autorização pelo WhatsApp" })).toBeVisible();
  await ampliarTexto();
  await semRolagemLateral(page, { mensagem: "editar cliente a 200 %" });

  // novo cliente etapa 1 a 200 %: campo de documento não corre por baixo do botão ABC
  await page.goto("/cadastros/clientes/novo");
  const campoDoc = page.getByTestId("etapa-documento");
  const botaoAbc = page.getByRole("button", { name: /Teclado com letras/ });
  await expect(campoDoc).toBeVisible();
  await ampliarTexto();
  await semRolagemLateral(page, { mensagem: "novo cliente etapa 1 a 200 %" });
  const docBox = (await campoDoc.boundingBox())!;
  const abcBox = (await botaoAbc.boundingBox())!;
  expect(docBox.x + docBox.width, "campo CPF ou CNPJ antes do botão ABC").toBeLessThanOrEqual(abcBox.x + 1);

  // ficha de fornecedor: sem rodapé, «Mais ações» no topo
  await page.goto(`/cadastros/fornecedores/${forn.id}`);
  await expect(page.getByRole("heading", { name: "Distribuidora Norte", level: 1 })).toBeVisible();
  await expect(page.locator(".cel-rodape")).toHaveCount(0);
  const maisTopo = page.locator(".cel-topo").getByRole("button", { name: "Mais ações" });
  await expect(maisTopo).toBeVisible();
  await maisTopo.click();
  await expect(page.getByRole("button", { name: "Excluir" })).toBeVisible();
});

test("clientes no celular: a letra do índice fica no alto e o «voltar» cai na mesma linha com nomes de 2 linhas", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("cel04volta", info);
  await cadastrarEmpresa(page, "Volta CEL04", email, { nome: "Admin Volta" });
  test.skip(!(await ehCelular(page)), "telas próprias do celular");
  const { post } = await apiLogada(page.request, email, { verificarGet: true });
  const n = (i: number) => String(i).padStart(2, "0");
  const nomes = [
    ...Array.from({ length: 45 }, (_, i) => `Lanchonete ${n(i)} Comércio Varejista de Utilidades Domésticas e Presentes`),
    ...Array.from({ length: 30 }, (_, i) => `Mercado ${n(i)} Comércio Varejista de Utilidades Domésticas e Presentes`),
  ];
  for (const nome of nomes) await post("/clientes", { tipo_pessoa: "PF", nome });

  await page.goto("/cadastros/clientes");
  const lista = page.getByTestId("lista-celular");
  await expect(lista.locator(".cel-linha", { hasText: "Lanchonete 00" })).toBeVisible();

  // o toque em «M» deixa a letra encostada no alto, mesmo depois de medidas as linhas de cima
  const indice = page.locator(".cel-az-indice");
  await indice.locator("li", { hasText: /^M$/ }).click();
  const folgaDaLetra = () =>
    page.evaluate(() => {
      const topo = document.querySelector(".cel-tela > header, .cel-tela > .cel-cabeca")!.getBoundingClientRect().bottom;
      return Math.abs(document.querySelector('.cel-az-grupo[data-letra="M"]')!.getBoundingClientRect().top - topo);
    });
  await expect(lista.locator(".cel-linha", { hasText: "Mercado 00" })).toBeVisible();
  await expect.poll(folgaDaLetra).toBeLessThanOrEqual(2);

  // descer aos poucos (todas as linhas são medidas), abrir uma ficha e voltar
  await page.evaluate(() => window.scrollTo(0, 0));
  for (let i = 0; i < 9; i++) {
    await page.evaluate(() => window.scrollBy(0, 400));
    await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
  }
  const alvo = await page.evaluate(() => {
    const li = [...document.querySelectorAll<HTMLElement>(".cel-az .cel-linha[data-ancora]")].find((x) => x.getBoundingClientRect().top > window.innerHeight * 0.4)!;
    return li.querySelector(".cel-linha-titulo")!.textContent!;
  });
  const linha = lista.locator(".cel-linha", { hasText: alvo });
  const topoDaLinha = async () => (await linha.boundingBox())?.y ?? -9999;
  const antes = await topoDaLinha();
  await linha.locator(".cel-linha-titulo").click();
  await expect(page.getByRole("heading", { level: 1, name: alvo })).toBeVisible();
  await page.goBack();
  await expect(linha).toBeVisible();
  await expect.poll(async () => Math.abs((await topoDaLinha()) - antes)).toBeLessThanOrEqual(2);
});

// LOJA-77: limite cadastrado zero. Sem a política de venda que o aplique é «sem limite», como na ficha do computador; com ela, o
// celular mostra R$ 0,00.
test("clientes no celular: limite zero só aparece como R$ 0,00 quando a política de venda o aplica", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("loja77zero", info);
  await cadastrarEmpresa(page, "Limite Zero LOJA77", email, { nome: "Admin Zero" });
  test.skip(!(await ehCelular(page)), "telas próprias do celular");
  const { post, cabecalho } = await apiLogada(page.request, email);
  const cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: "Mercearia Sem Crédito", documento: "52998224725", limite_credito: "0.00" })).id as string;

  await page.goto(`/cadastros/clientes/${cliente}`);
  await expect(page.getByText("Sem limite de crédito")).toBeVisible();

  // a política ativa é conferida no servidor (teste Go do VENDA-77); aqui a ficha recebe o aviso dele de que o zero vale
  await page.route(new RegExp(`/v1/clientes/${cliente}$`), async (rota) => {
    if (rota.request().method() !== "GET") return rota.fallback();
    const resposta = await rota.fetch();
    await rota.fulfill({ response: resposta, json: { ...(await resposta.json()), limite_zero_vale: true } });
  });
  // o Cliente 360 aplica a mesma regra no servidor, e a ficha do celular mostra a conta dele
  await page.route(new RegExp(`/v1/crm-campo/clientes/${cliente}/360`), async (rota) => {
    const resposta = await rota.fetch();
    const corpo = await resposta.json();
    await rota.fulfill({ response: resposta, json: { ...corpo, credito: { ...corpo.credito, limite: "0.00", disponivel: "0.00", uso_pct: null } } });
  });
  await page.reload();
  await expect(page.getByTestId("credito-disponivel")).toHaveText(/R\$\s0,00/);
  await expect(page.getByText(/Limite de R\$\s0,00 · em uso R\$\s0,00/)).toBeVisible();
  await expect(page.getByText("Sem limite de crédito")).toHaveCount(0);
  await semRolagemLateral(page, { mensagem: "ficha com limite zero" });

  // VALOR-78: o pedido do app do vendedor usa o mesmo aviso do servidor ao escolher o cliente
  const loja = (await (await page.request.get("/v1/auth/me", { headers: cabecalho })).json()).loja_atual.id as string;
  await post("/produtos", { nome: "Produto Limite Zero", custo: "4", valor_venda: "10", lojas: [{ loja_id: loja, atual: "20" }] });
  await adicionarAoPedido(page, "Produto Limite Zero");
  await page.goto("/campo/pedido?passo=cliente");
  await escolherClienteCelular(page, "Mercearia Sem Crédito");
  await expect(page.getByTestId("campo-cliente-ficha")).toContainText(/Limite R\$\s*0,00 · em uso R\$\s*0,00 · disponível R\$\s*0,00/);
});

// VALOR-78: na edição por partes, a gravação recusada marca a parte onde está o campo.
test("clientes no celular: a parte com campo recusado é marcada na aba", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("valor78partes", info);
  await cadastrarEmpresa(page, "Partes VALOR78", email, { nome: "Admin Partes" });
  test.skip(!(await ehCelular(page)), "telas próprias do celular");
  const { post } = await apiLogada(page.request, email);
  const cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: "Mercearia Partes", documento: "52998224725" })).id as string;

  await page.goto(`/cadastros/clientes/${cliente}`);
  await page.getByRole("button", { name: "Editar" }).click();
  await page.route(new RegExp(`/v1/clientes/${cliente}$`), (rota) =>
    rota.request().method() === "PUT"
      ? rota.fulfill(respostaProblema(422, "Unprocessable Entity", { detail: "Confira os campos.", errors: [{ location: "body.venda_motivo", message: "Informe o motivo." }, { location: "body.enderecos[0].cep", message: "CEP inválido." }, { location: "body.aviso_venda", message: "Aviso longo demais." }] }))
      : rota.fallback(),
  );
  await page.getByRole("button", { name: "Salvar cliente" }).click();
  for (const parte of [/Endereços.*há campo a corrigir/, /Crédito.*há campo a corrigir/, /Complementos.*há campo a corrigir/]) await expect(page.getByRole("tab", { name: parte })).toBeVisible();
  await expect(page.getByRole("tab", { name: /Contatos.*há campo a corrigir/ })).toHaveCount(0);
  await expect(page.getByRole("tab", { name: /Dados gerais.*há campo a corrigir/ })).toHaveCount(0);
});
