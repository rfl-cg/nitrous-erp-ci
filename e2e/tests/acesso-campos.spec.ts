import { provarPergunta } from "./helpers/acesso";
import { expect, test, type Page, type Route, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { sqlNoBanco } from "./helpers/banco";
import { escolherOpcaoToque } from "./helpers/campos";
import { salvarAjuste } from "./helpers/estoque-celular";
import { apiLogada, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { abrirParte, botaoMaisDaLista, botaoSalvarCadastro } from "./helpers/cadastro";
import { ehCelular } from "./helpers/navegacao";

// PERM-17: campos sensíveis na tela. Roda no computador e em todos os perfis de toque (o nome acesso-campos entra na seleção `toque`).
//
// Com E2E_DB (pilha própria) o módulo «clientes» vai para «ativo» e quem mascara é o servidor. Sem banco, a resposta mascarada é montada por
// page.route e o spec confere o lado do navegador (o que aparece, o «Mostrar» e o que o salvar manda de volta). O lado do servidor (modos,
// máscara, gravação, revelar com registro, planilhas e MCP) é o do TestAcessoPERM17 e do TestAcessoVarreduraCampos, em Go.

const CPF = "529.982.247-25";
const CPF_MASCARA = "•••.982.247-••";
const RUA = "Rua das Flores";

const cliente = {
  tipo_pessoa: "PF",
  ativo: true,
  nome: "Cliente Campos E2E",
  documento: "52998224725",
  email: "campos.cliente@nitrous.test",
  celular: "(71) 98888-1234",
  limite_credito: "1500.00",
  enderecos: [{ principal: true, cep: "40000-000", logradouro: RUA, numero: "77", cidade: "Salvador", uf: "BA" }],
  contatos: [{ nome: "Recado", valor: "(71) 97777-4321" }],
};

/** A resposta que o servidor daria com pessoal e contato em «revelar» e crédito em «ocultar». */
function mascarar(c: Record<string, any>) {
  const { limite_credito: _l, ...resto } = c;
  return {
    ...resto,
    documento: CPF_MASCARA,
    documento_formatado: CPF_MASCARA,
    email: "c•••@nitrous.test",
    celular: "(71) •••••-1234",
    enderecos: c.enderecos.map((e: object) => ({ ...e, cep: "••••", logradouro: "••••", numero: "••••" })),
    contatos: c.contatos.map((e: object) => ({ ...e, valor: "(71) •••••-4321" })),
    situacao: "",
    limite_em_uso: "",
    em_aberto: "",
    limite_comprometido: "",
    campos_ocultos: ["credito"],
    campos_revelaveis: ["contato", "pessoal"],
  };
}

async function simular(page: Page, id: string, original: Record<string, any>) {
  const visto: { corpo?: Record<string, any>; revelados: string[] } = { revelados: [] };
  await page.route(`**/v1/clientes/${id}`, async (route: Route) => {
    if (route.request().method() === "PUT") visto.corpo = route.request().postDataJSON();
    // o PUT não segue para o servidor: a pilha em compat gravaria a máscara que só o spec montou
    await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(mascarar(original)) });
  });
  await page.route("**/v1/acesso/revelar", async (route: Route) => {
    const { campo } = route.request().postDataJSON() as { campo: string };
    visto.revelados.push(campo);
    await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ campo, valor: campo === "documento" ? "52998224725" : RUA }) });
  });
  return visto;
}

async function conferirLarguras(page: Page, info: TestInfo, nome: string) {
  const inicial = page.viewportSize()!;
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    for (const largura of perfil(info).larguras) {
      await page.setViewportSize({ width: largura, height: inicial.height });
      await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `rolagem lateral em ${nome} (${largura}, ${tema})` });
    }
    await page.screenshot({ path: info.outputPath(`${nome}-${tema}.png`), fullPage: true });
  }
  await page.setViewportSize(inicial);
  await aplicarTema(page, "light");
}

test("aba «Campos»: o modo por classe é salvo e volta ao reabrir", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "campos-aba", empresa: "Campos E2E", nome: "Dono Campos", base }, info);
  await entrar(page, api.email, { exato: true, titulo: "Dono" });

  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "Campos" }).click();
  const editor = page.getByTestId("cmp-editor");
  await expect(editor).toContainText("Nenhum módulo usa o controle novo ainda");
  // valor em dinheiro não se mascara: só herdar, ver ou ocultar
  await expect(page.getByTestId("cmp-modo-custo").locator("option")).toHaveText(["Herdar", "Ver", "Oculto"]);
  await page.getByTestId("cmp-modo-pessoal").selectOption("revelar");
  await page.getByTestId("cmp-modo-contato").selectOption("mascarar");
  await provarPergunta(page, () => page.getByTestId("cmp-salvar").click(), "Alterar campos", () => api.get("/acesso/campos?sujeito_tipo=empresa"));
  await expect(page.getByText("Campos salvos.")).toBeVisible();
  const gravado = await api.get("/acesso/campos?sujeito_tipo=empresa");
  expect(gravado.campos).toEqual([
    { classe: "contato", modo: "mascarar" },
    { classe: "pessoal", modo: "revelar" },
  ]);

  await page.reload();
  await page.getByRole("tab", { name: "Campos" }).click();
  await expect(page.getByTestId("cmp-modo-pessoal")).toHaveValue("revelar");
  await expect(page.getByTestId("cmp-modo-comissao")).toHaveValue("");
  await conferirLarguras(page, info, "01-aba-campos");
});

test("cadastro protegido: CPF mascarado, «Mostrar», campo oculto e salvar sem mandar o que não se vê", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "campos-ficha", empresa: "Campos Ficha E2E", nome: "Dono Ficha", base }, info);
  const criado = await api.post("/clientes", cliente);
  const original = await api.get(`/clientes/${criado.id}`);
  await entrar(page, api.email, { exato: true, titulo: "Dono" });

  const real = sqlNoBanco(`UPDATE acesso_config SET modo = '{"clientes":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${api.email}')`);
  if (real)
    await api.put("/acesso/campos", {
      sujeito_tipo: "empresa",
      campos: [
        { classe: "pessoal", modo: "revelar" },
        { classe: "contato", modo: "revelar" },
        { classe: "credito", modo: "ocultar" },
      ],
    });
  const visto = real ? null : await simular(page, criado.id, original);

  await page.goto(`/cadastros/clientes/${criado.id}`);
  await expect(page.getByTestId("valor-documento")).toHaveText(CPF_MASCARA);
  await expect(page.getByText(CPF)).toHaveCount(0);
  await expect(page.getByText(RUA)).toHaveCount(0);
  await expect(page.getByText("Oculto para o seu acesso").first()).toBeVisible();
  // o foco no botão não pode deslocar o cartão da ficha (senão o clique se perde)
  const cartao = page.locator((await ehCelular(page)) ? ".cf-dados" : ".ficha-card");
  // no celular o botão fica abaixo da dobra: centrado antes de medir, o foco não rola a página e só o deslocamento do cartão conta
  await page.getByTestId("mostrar-documento").evaluate((el) => el.scrollIntoView({ block: "center" }));
  const topo = (await cartao.boundingBox())!.y;
  await page.getByTestId("mostrar-documento").focus();
  expect((await cartao.boundingBox())!.y).toBeCloseTo(topo, 0);
  await page.getByTestId("mostrar-documento").click();
  await expect(page.getByTestId("valor-documento")).toHaveText(CPF);
  if (visto) expect(visto.revelados).toEqual(["documento"]);
  await conferirLarguras(page, info, "02-ficha");

  await page.goto(`/cadastros/clientes/${criado.id}/editar`);
  await expect(page.getByTestId("valor-documento")).toHaveText(CPF_MASCARA);
  await expect(page.getByTestId("oculto-limite_credito")).toBeDisabled();
  await expect(page.getByTestId("alterar-celular")).toBeVisible();
  await abrirParte(page, "Contatos"); // CEL-04: no celular o formulário é por partes
  await expect(page.getByTestId("alterar-contatos.0.valor")).toBeVisible();
  await abrirParte(page, "Endereços");
  await page.getByTestId("mostrar-enderecos.0.logradouro").click();
  await expect(page.getByTestId("valor-enderecos.0.logradouro")).toHaveText(RUA);
  await conferirLarguras(page, info, "03-formulario");
  await abrirParte(page, "Dados gerais");
  await page.getByTestId("nome").fill("Cliente Campos Editado");
  await botaoSalvarCadastro(page).click();
  await expect(page).toHaveURL(new RegExp(`/cadastros/clientes/${criado.id}$`));

  if (visto) {
    const corpo = visto.corpo!;
    expect(corpo.nome).toBe("Cliente Campos Editado");
    expect(corpo.documento).toBe(CPF_MASCARA); // o mostrado não entra no formulário: volta a máscara e o servidor mantém o gravado
    expect(corpo.enderecos[0].id).toBeTruthy(); // é pelo id que o servidor mantém a linha
    expect(corpo.contatos[0].id).toBeTruthy();
    expect(corpo).not.toHaveProperty("campos_ocultos");
    expect(corpo).not.toHaveProperty("campos_revelaveis");
    expect(corpo).not.toHaveProperty("limite_credito");
  } else {
    sqlNoBanco(`UPDATE acesso_config SET modo = '{}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${api.email}')`);
    const depois = await api.get(`/clientes/${criado.id}`);
    expect(depois.nome).toBe("Cliente Campos Editado");
    expect(depois.documento_formatado).toBe(CPF);
    expect(depois.celular).toBe(original.celular);
    expect(depois.limite_credito).toBe(original.limite_credito);
    expect(depois.enderecos[0].logradouro).toBe(RUA);
    expect(depois.contatos[0].valor).toBe(original.contatos[0].valor);
  }
});

test("a lista de e-mails preserva o motivo ao pedir aprovação e baixa uma vez", async ({ page, request, browser }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "exp-campos", empresa: "Saída de contatos", nome: "Dona Exportação", base }, info);
  const loja = (await dono.get("/lojas"))[0].id;
  const grupo = await dono.post("/grupos-acesso", { nome: "Revisão", permissoes: ["alcada.ver", "alcada.aprovar"] });
  const email = "ap." + dono.email;
  await dono.post("/funcionarios", { nome: "Revisora", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  await dono.post("/clientes", cliente);
  await dono.put("/config/alcada/opcoes", { links_por_mensagem: false, exportacao: { motivo_acima: 0, aprovar_acima: 0, marca: true } });
  const ativo = sqlNoBanco(`UPDATE acesso_config SET modo = '{"cadastros":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${dono.email}')`, process.env.E2E_DB_LIMITES);
  test.skip(!ativo, "sem E2E_DB_LIMITES para ligar o módulo");
  await entrar(page, dono.email, { aguardarSaida: true });
  await page.goto("/cadastros/clientes");
  const abrir = async () => {
    await botaoMaisDaLista(page).click();
    await page.getByRole("button", { name: "Exportar e-mails" }).click();
    await page.getByLabel("Motivo da exportação", { exact: true }).fill("Conferência – revisão");
    await page.getByTestId("exportacao-baixar").click();
    await expect(page.getByTestId("exportacao-pedir")).toBeEnabled();
    await expect(page.getByLabel("Motivo da exportação", { exact: true })).toHaveValue("Conferência – revisão");
  };
  await abrir();
  await page.getByTestId("exportacao-pedir").click();
  await expect(page.getByTestId("exportacao-aguardando")).toBeVisible();
  await semRolagemLateral(page);
  const revisora = await apiLogada(request, email);
  const lista = (await revisora.get("/aprovacoes?tipo=exportacao&estado=pendente")).items;
  expect(lista).toHaveLength(1);
  // a exportação não tem tela própria: a revisora decide na linha da fila de aprovações
  const ctx = await contextoDoPerfil(browser, info);
  try {
    const fila = await ctx.newPage();
    await entrar(fila, email, { exato: true, aguardarSaida: true });
    await fila.goto("/configuracoes/aprovacoes-mcp");
    const linha = fila.getByTestId("am-linha-alcada");
    await expect(linha).toHaveCount(1);
    await semRolagemLateral(fila);
    await linha.getByTestId("aprovar").click();
    await expect(linha).toHaveCount(0);
  } finally {
    await ctx.close();
  }
  const download = page.waitForEvent("download");
  await page.getByTestId("exportacao-baixar").click();
  expect(await (await download).failure()).toBeNull();
  await abrir();
});

// custo-58: com o custo oculto, nenhuma tela de compra entrega um valor do qual se tire o custo unitário, e salvar não zera o gravado.
test("compras com o custo oculto: sem valores na lista, na ficha, no formulário e na cotação, e salvar mantém o gravado", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "campos-compra", empresa: "Campos Compra E2E", nome: "Dono Compra", base }, info);
  const tenant = `tenant_id = (SELECT tenant_id FROM users WHERE email = '${api.email}')`;
  const fornecedor = await api.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Torrefação Serra", razao_social: "Torrefação Serra Ltda", documento: "04221987000125" });
  const loja = (await api.get("/lojas"))[0].id;
  const item = await api.post("/produtos", { nome: "Café torrado 1 kg", custo: "83,77", lojas: [{ loja_id: loja, atual: "0" }], fornecedores: [{ fornecedor_id: fornecedor.id, preco: "83,77" }] });
  const emAberto = (await api.get("/situacoes-compra"))[0].id;
  const dia = "2026-11-12"; // a ficha, o formulário e a cotação abrem pelo endereço: o mês da lista não importa
  const compra = await api.post("/compras-produtos", { fornecedor_id: fornecedor.id, data_emissao: dia, situacao_id: emAberto, frete: "91,23", itens: [{ item_id: item.id, quantidade: "7", custo_unit: "83,77" }] });
  const cotacao = await api.post("/cotacoes", { data: dia, itens: [{ item_id: item.id, quantidade: "7" }], fornecedores: [{ fornecedor_id: fornecedor.id, email: "vendas.serra@nitrous.test" }] });
  const token = String(cotacao.fornecedores[0].link).split("/").pop();
  const resposta = await request.put(`${base}/v1/publico/cotacoes/${token}`, { data: { frete: "91,23", itens: [{ id: cotacao.itens[0].id, valor_unit: "83,77" }] } });
  expect(resposta.ok(), await resposta.text()).toBeTruthy();
  await entrar(page, api.email, { exato: true, titulo: "Dono" });

  const corpo = page.locator("body");
  // gaveta: <aside> no computador, folha no tablet; no celular a compra abre em página própria (CEL-10)
  const ficha = perfil(info).celular ? page.getByTestId("compra-pagina-celular") : page.getByRole("dialog", { name: "Compra" }).or(page.getByRole("complementary", { name: "Compra" }));
  // 83,77 unitário, 586,39 de itens, 91,23 de frete e 677,62 de total
  const semValores = async () => {
    await expect(corpo).not.toContainText(/83,77|586,39|91,23|677,62|NaN|R\$\s0,00/);
  };
  await page.goto(`/estoque/compras-produtos?compra=${compra.id}`);
  await expect(ficha).toContainText("677,62"); // o cenário mostra os valores a quem os vê

  test.skip(!sqlNoBanco(`UPDATE acesso_config SET modo = '{"estoque":"ativo"}'::jsonb WHERE ${tenant}`), "sem E2E_DB para ligar o módulo");
  await api.put("/acesso/campos", { sujeito_tipo: "empresa", campos: [{ classe: "custo", modo: "ocultar" }] });

  // lista e ficha: fornecedor e quantidade continuam; valores e envio do pedido saem
  await page.reload();
  await expect(ficha).toContainText("Torrefação Serra");
  await expect(ficha).toContainText("Café torrado 1 kg");
  await expect(ficha).toContainText("—");
  await expect(page.getByTestId("enviar-ao-fornecedor")).toHaveCount(0);
  await semValores();
  await conferirLarguras(page, info, "04-compra-sem-custo");

  // aprovação: o valor existe e a tela diz que está oculto, na ficha e na fila
  await api.put("/config/alcada", { versao: "0001-01-01T00:00:00Z", tipo: "compra", limite: "100", ativo: true });
  await api.post("/aprovacoes", { tipo: "compra", alvo_id: compra.id, motivo: "Reposição" });
  await page.reload();
  await expect(ficha.getByTestId("valor-oculto")).toContainText("Valor oculto para o seu acesso");
  await semValores();
  await page.goto("/configuracoes/aprovacoes-mcp");
  const pedido = page.getByTestId("am-linha-alcada");
  await expect(pedido).toContainText("Compra nº 1");
  await expect(pedido).toContainText("Valor oculto para o seu acesso");
  // no cartão do celular o aviso não pode espremer a outra coluna (fora do celular a linha é de tabela e não tem cartão)
  for (const campo of await pedido.locator(".cartao-campo:not(.acoes)").all()) expect((await campo.boundingBox())!.width).toBeGreaterThan(90);
  await semValores();
  await conferirLarguras(page, info, "04b-aprovacao-sem-custo");

  // formulário: os campos de dinheiro aparecem desligados e o total é «—»
  await page.goto(`/estoque/compras-produtos/${compra.id}/editar`);
  await expect(page.getByTestId("custo-oculto")).toBeVisible();
  await expect(page.getByLabel("Valor de custo de Café torrado 1 kg")).toBeDisabled();
  await expect(page.getByLabel("Valor de custo de Café torrado 1 kg")).toHaveValue("");
  await expect(page.getByLabel("Valor do frete")).toBeDisabled();
  await expect(page.getByTestId("total-compra")).toHaveText("—");
  await semValores();
  await conferirLarguras(page, info, "05-formulario-sem-custo");
  // CT-10: numa linha digitada, marcar como uso e consumo ou ativo a deixaria sem valor; o menu da linha não aparece
  await expect(page.getByTestId("linha-marcar")).toHaveCount(0);
  await page.goto("/estoque/compras-produtos/nova");
  if (perfil(info).celular) {
    await escolherOpcaoToque(page, true, "Fornecedor", "Torrefação", /Torrefação Serra/);
    await page.getByRole("button", { name: "Continuar", exact: true }).click();
  }
  await escolherOpcaoToque(page, perfil(info).toque, "Buscar produto por nome, código ou leitor", "café", /Café torrado 1 kg/);
  await expect(page.getByLabel("Quantidade de Café torrado 1 kg")).toBeVisible();
  await expect(page.getByTestId("linha-marcar")).toHaveCount(0);
  await page.goto(`/estoque/compras-produtos/${compra.id}/editar`);
  await expect(page.getByLabel("Quantidade de Café torrado 1 kg")).toBeVisible();
  await page.getByLabel("Quantidade de Café torrado 1 kg").fill("8");
  await page.getByTestId("salvar-compra").click();
  await expect(page).toHaveURL(/\/estoque\/compras-produtos(\?.*)?$/);
  await expect(page.getByText(/Compra nº \d+ salva/)).toBeVisible();
  await semValores();

  // produto (custo-escrita-59): ao editar, os campos de custo saem, o preço de compra do fornecedor fica desligado e salvar mantém o gravado
  await page.goto(`/itens/produtos/${item.id}/editar`);
  await expect(page.getByTestId("forn-preco-0")).toBeDisabled();
  await expect(page.getByTestId("forn-preco-0")).toHaveValue("");
  await expect(page.getByTestId("custo-final")).toHaveCount(0);
  await expect(corpo).not.toContainText(/83,77|NaN/);
  await conferirLarguras(page, info, "05b-produto-sem-custo");
  await page.getByTestId("salvar").click();
  await expect(page.getByText("Produto atualizado")).toBeVisible();

  // ajuste de estoque pela tela: sem custo digitado, vale o do cadastro
  await page.goto(`/estoque/ajustes/novo?item=${item.id}&qtd=2`);
  await salvarAjuste(page, perfil(info).celular); // no celular o salvamento passa pela folha de confirmação
  await expect(page.getByText(/Ajuste nº \d+ salvo/)).toBeVisible();
  await expect(corpo).not.toContainText(/83,77|167,54|NaN/);

  // tabela de preço: nem o ajuste em massa nem a tabela nova oferecem o custo como base
  await page.goto("/itens/auxiliares");
  await page.getByRole("tab", { name: "Valores de venda" }).click();
  await page.getByRole("button", { name: "Ajustar em massa" }).click();
  const janela = page.getByRole("dialog");
  await expect(janela.getByRole("option", { name: "Aumentar/reduzir o preço atual em %" })).toBeAttached();
  await expect(janela.getByRole("option", { name: "Aplicar margem sobre o custo" })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Novo valor de venda" }).click();
  await expect(janela.getByRole("option", { name: "Valor fixo" })).toBeAttached();
  await expect(janela.getByRole("option", { name: "Custo com margem sugerida" })).toHaveCount(0);
  await expect(janela).not.toContainText("Lucro sugerido");
  await page.keyboard.press("Escape");

  // cotação respondida: sem preços, sem «menor preço» e sem os links do fornecedor
  await page.goto(`/estoque/cotacoes/${cotacao.id}`);
  const comparativo = page.getByTestId("comparativo");
  await expect(comparativo).toContainText("Café torrado 1 kg");
  await expect(comparativo.locator("td.best")).toHaveCount(0);
  await expect(comparativo.getByText("Menor preço")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Copiar links" })).toHaveCount(0);
  await semValores();
  await conferirLarguras(page, info, "06-cotacao-sem-custo");

  // pedido de um agente que não é de compra: os argumentos ficam de fora e a tela avisa antes de aprovar
  await api.put("/config/mcp", { expira_horas: 24, dono_aprova: true, regras: [{ classe: "cadastros", modo: "pedir" }] });
  const chave = (await api.post("/chaves-api", { nome: "Agente de preços E2E", escopos: ["mcp:read", "mcp:write"] })).chave as string;
  const chamar = async (name: string, args: object) => {
    const r = await request.post("/mcp", {
      headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
      data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name, arguments: args } },
    });
    return r.text();
  };
  // custo-escrita-59: o agente de quem não vê o custo não propõe preço de fornecedor; a recusa vem antes do pedido
  expect(await chamar("definir_preco_fornecedor_item", { produto_id: item.id, fornecedor_id: fornecedor.id, preco: "99,37" })).toContain("não permite ver o custo");
  const agente = await chamar("atualizar_produto", {
    id: item.id,
    campos: { nome: "Café torrado 1 kg", lojas: [{ loja_id: loja }], fornecedores: [{ fornecedor_id: fornecedor.id }] },
    justificativa_pedido: "O preço subiu para 99,37",
  });
  const idPedido = /pedido_id\\?"\s*:\s*\\?"([0-9a-f-]{36})/.exec(agente)?.[1];
  expect(idPedido, agente).toBeTruthy();
  const semPreco = async () => {
    await semValores();
    await expect(corpo).not.toContainText(/99[.,]37/);
  };
  await page.goto(`/configuracoes/aprovacoes-mcp/${idPedido}`);
  await expect(page.getByTestId("parte-oculta")).toContainText("Parte do pedido não é mostrada para o seu perfil.");
  await expect(corpo).not.toContainText("Nenhuma diferença");
  await semPreco();
  await conferirLarguras(page, info, "06b-pedido-parte-oculta");
  await page.getByTestId("am-aprovar").click();
  await expect(page.getByTestId("parte-oculta-aprovar")).toBeVisible();
  await semPreco();
  await page.getByTestId("am-confirmar-aprovar").click();
  await expect(page.getByTestId("am-desfecho")).toContainText("Aprovad");
  await semPreco();

  // quem vê o custo acha tudo como estava, com o total acompanhando a quantidade nova
  sqlNoBanco(`UPDATE acesso_config SET modo = '{}'::jsonb WHERE ${tenant}`);
  const depois = await api.get(`/compras-produtos/${compra.id}`);
  expect(Number(depois.itens[0].custo_unit)).toBe(83.77);
  expect(Number(depois.frete)).toBe(91.23);
  expect(Number(depois.total)).toBe(761.39);
  const produto = await api.get(`/produtos/${item.id}`);
  expect(Number(produto.custo)).toBe(83.77);
  expect(Number(produto.fornecedores[0].preco)).toBe(83.77);
  expect(depois.parcelas.reduce((s: number, p: { valor: string }) => s + Math.round(Number(p.valor) * 100), 0)).toBe(76139);
});
