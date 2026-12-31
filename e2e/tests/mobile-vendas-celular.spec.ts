// CEL-06: vendas e orçamentos no celular. A lista por data com o total, o «voltar» que reencontra a busca, a seleção, a
// venda com uma ação preenchida e os itens como linha de produto, e o aviso de falta de conexão. No computador e no tablet
// a lista e a venda seguem as de sempre, cobertas pelos outros testes.
import { expect, test } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { linhaDoNumero, selecionarNaLista } from "./helpers/pedido-celular";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

test("lista por data, uma ação preenchida na venda, busca lembrada na volta e sem conexão sem tela de erro", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "telas só do celular: no computador e no tablet a lista e a venda não mudam");
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "vendascel", empresa: "Vendas Celular E2E", nome: "Dona das Vendas" }, info);
  const lojas = await api.get("/lojas");
  const servico = (await api.post("/servicos", { nome: "Instalação de câmara fria com balcão refrigerado", custo: "10", valor_venda: "100,00", lojas: [{ loja_id: lojas[0].id }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Mercadinho Aurora do Recôncavo e Comércio de Alimentos" })).id as string;
  const venda = await api.post("/vendas", { cliente_id: cliente, data: hoje(), itens: [{ item_id: servico, quantidade: "1", valor_unit: "1234567,89" }] }); // data-real: a lista abre no mês corrente

  await entrar(page, api.email, { titulo: "Dona" });
  await page.goto("/vendas");
  await expect(page.getByTestId("total-da-lista")).toContainText("Total de 1 venda");
  await expect(page.getByTestId("total-da-lista")).toContainText("1.234.567,89");
  const linha = linhaDoNumero(page, venda.numero_venda);
  await expect(linha).toContainText("1.234.567,89");
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `lista (${tema})` });
    await verificaLayout(page, { minimo: 44 });
  }
  await aplicarTema(page, "light");

  // a venda: uma só ação preenchida, «Enviar» ao lado e o item com os três títulos, sem «×» nem «un»
  const busca = page.getByRole("searchbox", { name: "Cliente, CPF/CNPJ ou número" });
  await busca.fill("Aurora");
  await linha.getByRole("link").click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(`Venda nº ${venda.numero_venda}`);
  const rodape = page.getByTestId("rodape-tarefa");
  await expect(page.locator(".vd-cel .btn.primary:visible")).toHaveCount(1);
  await expect(rodape.getByRole("button", { name: "Enviar", exact: true })).toBeVisible();
  const item = page.locator(".vd-cel .lp").first();
  await expect(item).toContainText(/Quantidade\s*1\s*Preço\s*R\$\s1\.234\.567,89\s*Total\s*R\$\s1\.234\.567,89/);
  await expect(item).not.toContainText("×");
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `venda (${tema})` });
    await verificaLayout(page, { minimo: 44 });
  }
  await aplicarTema(page, "light");

  // a volta reencontra a busca; entrar e sair da seleção também não a perde
  await page.getByRole("button", { name: "Voltar", exact: true }).click();
  await expect(busca).toHaveValue("Aurora");
  await selecionarNaLista(page, info);
  await expect(rodape).toContainText("Selecione uma venda");
  await linha.getByRole("checkbox").check();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("1 selecionada");
  await verificaLayout(page, { minimo: 44 });
  await page.getByRole("button", { name: "Fechar seleção", exact: true }).click();
  await expect(busca).toHaveValue("Aurora");

  // sem conexão a lista diz o que houve, sem a tela de erro; com a rede de volta, carrega
  const orcamentos = /\/v1\/orcamentos\?/;
  await page.route(orcamentos, (rota) => rota.abort("internetdisconnected"));
  await page.goto("/orcamentos");
  await expect(page.getByText("Sem conexão com a internet")).toBeVisible({ timeout: 15_000 });
  await expect(page.getByRole("alert").filter({ hasText: "Não foi possível carregar" })).toHaveCount(0);
  await semRolagemLateral(page);
  await page.unroute(orcamentos);
  await page.getByRole("button", { name: "Tentar novamente", exact: true }).click();
  await expect(page.getByText("Sem conexão com a internet")).toHaveCount(0);
});

// Toque duplo: o segundo toque não pode decidir, vender nem enviar o que a pessoa não viu. Nenhum e-mail real sai daqui.

test("aprovação: toque duplo não decide, o resumo fecha a soma e a rejeição leva o motivo", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "telas só do celular");
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "vdaprova", empresa: "Vendas Aprovação E2E", nome: "Dono das Vendas" }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const tabela = (await api.get("/tabelas-preco"))[0].id as string;
  const item = (await api.post("/produtos", { nome: "Freezer horizontal", custo: "10,00", precos: [{ tabela_id: tabela, valor: "100,00" }], lojas: [{ loja_id: loja, atual: "50" }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Padaria da Aprovação" })).id as string;
  // 10 × R$ 100,00 com 10 % no item e 2 % no total, mais R$ 20,00 de frete: desconto médio de 11,8 % e total de R$ 902,00
  await api.put("/config/alcada", { versao: "0001-01-01T00:00:00Z", tipo: "venda", limite: "500", limite_desconto: "5", ativo: true });
  const orc = (await api.post("/orcamentos", { cliente_id: cliente, data: hoje(), frete: "20,00", desconto: "2", desconto_tipo: "percentual", itens: [{ item_id: item, quantidade: "10", desconto: "10", desconto_tipo: "percentual" }] })).id as string; // data-real: o documento é de hoje
  const grupo = (await api.post("/grupos-acesso", { nome: "Aprovadores", permissoes: ["alcada.aprovar", "alcada.ver", "vendas.orcamentos.ver"] })).id as string;
  const aprovador = `aprovador.${Date.now().toString(36)}.${info.project.name}@nitrous.test`;
  await api.post("/funcionarios", { nome: "Gerente que aprova", email: aprovador, lojas: [loja], horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] }, acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
  await api.post("/aprovacoes", { tipo: "venda", alvo_id: orc });
  const estado = async () => (await api.get(`/aprovacoes/situacao?tipo=venda&alvo_id=${orc}`)).aprovacao.estado as string;

  let aprovacoes = 0;
  page.on("request", (r) => {
    if (r.method() === "POST" && /\/aprovacoes\/[^/]+\/aprovar/.test(r.url())) aprovacoes++;
  });
  await entrar(page, aprovador, { exato: true, aguardarSaida: true });
  await page.goto(`/orcamentos/${orc}`);
  const analisar = page.getByRole("button", { name: "Analisar aprovação", exact: true });
  await expect(analisar).toBeVisible();
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  await analisar.dblclick();

  const tela = page.getByTestId("aprovar-celular");
  await expect(tela).toBeVisible();
  expect(await page.evaluate(() => window.scrollY)).toBe(0); // abre pelo cliente e pelo total, não no meio
  await expect(tela).toContainText(/Subtotal\s*R\$\s900,00\s*Desconto\s*− R\$\s18,00\s*Frete\s*R\$\s20,00\s*Total\s*R\$\s902,00/);
  await expect(tela).toContainText("Desconto médio: 11,8");
  await expect(tela).toContainText(/Valor acima do limite em R\$\s402,00/);
  await semRolagemLateral(page, { mensagem: "aprovação" });
  await verificaLayout(page, { minimo: 44 });
  expect(aprovacoes).toBe(0);
  expect(await estado()).toBe("pendente");

  // a volta repõe a posição da página
  await page.getByRole("button", { name: "Voltar", exact: true }).click();
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(0);

  await analisar.click();
  await page.getByTestId("rodape-tarefa").getByRole("button", { name: "Rejeitar", exact: true }).click();
  const folha = page.getByRole("dialog", { name: "Rejeitar aprovação" });
  await folha.getByTestId("motivo-rejeicao").fill("Desconto acima do combinado");
  await folha.getByTestId("confirmar-rejeicao").click();
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Aprovação rejeitada");
  expect(await estado()).toBe("rejeitada");
});

test("toque duplo em «Gerar venda» com resposta demorada gera uma venda e não emite nota; a seta volta à lista", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "telas só do celular");
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "vdtoque", empresa: "Vendas Toque E2E", nome: "Dona do Toque" }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const servico = (await api.post("/servicos", { nome: "Montagem de gôndola", custo: "10", valor_venda: "100,00", lojas: [{ loja_id: loja }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Mercado do Toque" })).id as string;
  const orc = await api.post("/orcamentos", { cliente_id: cliente, data: hoje(), itens: [{ item_id: servico, quantidade: "1" }] }); // data-real: a lista abre no mês corrente

  await entrar(page, api.email, { titulo: "Dona" });
  await page.goto("/");
  await page.goto("/orcamentos");
  const linha = linhaDoNumero(page, orc.numero_orcamento, "orcamento");
  await linha.getByRole("link").click();
  await expect(page.getByTestId("pedido-celular")).toBeVisible();
  // a seta volta à mesma entrada: o «voltar» do aparelho não reabre o orçamento
  await page.getByRole("button", { name: "Voltar", exact: true }).click();
  await expect(linha).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(/\/$/);
  await page.goForward();
  await linha.getByRole("link").click();

  let vendas = 0;
  let notas = 0;
  let soltar!: () => void;
  const presa = new Promise<void>((r) => (soltar = r));
  page.on("request", (r) => {
    if (r.method() === "POST" && r.url().includes("/v1/fiscal/nf")) notas++;
  });
  await page.route(/\/v1\/orcamentos\/[^/]+\/gerar-venda/, async (rota) => {
    vendas++;
    await presa;
    await rota.continue();
  });
  const rodape = page.getByTestId("rodape-tarefa");
  await rodape.getByRole("button", { name: "Gerar venda", exact: true }).dblclick();
  const ocupado = rodape.getByRole("button", { name: "Gerando venda…" });
  await expect(ocupado).toHaveAttribute("aria-busy", "true");
  await ocupado.dispatchEvent("click");
  soltar();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(/^Venda nº \d+$/);
  expect(vendas).toBe(1);
  expect(notas).toBe(0);
});

test("seleção avisa quantos carregou, filtro recusado fica na folha e o e-mail em lote pergunta antes e sai uma vez", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "telas só do celular");
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "vdlote", empresa: "Vendas Lote E2E", nome: "Dona do Lote" }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const servico = (await api.post("/servicos", { nome: "Visita técnica", custo: "10", valor_venda: "100,00", lojas: [{ loja_id: loja }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente do Lote", email: "lote@nitrous.test" })).id as string;
  for (let i = 0; i < 31; i++) await api.post("/orcamentos", { cliente_id: cliente, data: hoje(), itens: [{ item_id: servico, quantidade: "1" }] }); // data-real: a lista abre no mês corrente
  let envios = 0;
  // o envio é respondido aqui: nada chega ao servidor de e-mail
  await page.route(/\/v1\/orcamentos\/enviar$/, (rota) => {
    envios++;
    return rota.fulfill({ json: { enviados: 30, falhas: [], sem_email: false, texto: "" } });
  });

  await entrar(page, api.email, { titulo: "Dona" });
  await page.goto("/orcamentos");
  await expect(page.getByTestId("total-da-lista")).toContainText("Total de 31 orçamentos");

  // «1.000» no valor o servidor recusa: a folha fica aberta e diz o que corrigir
  await page.getByRole("button", { name: /^Filtros/ }).click();
  const filtros = page.getByRole("dialog", { name: "Filtrar orçamentos" });
  await filtros.getByRole("textbox", { name: "Valor mínimo" }).fill("1.000");
  await filtros.getByRole("button", { name: /^Exibir / }).click();
  await expect(filtros.getByRole("alert")).toContainText("casas decimais");

  // sem sinal, «Exibir» responde na hora: a folha fecha e a faixa do alto diz que não há conexão; com o sinal de volta, a lista carrega
  await page.context().setOffline(true);
  await filtros.getByRole("textbox", { name: "Valor mínimo" }).fill("0,01");
  await filtros.getByRole("button", { name: /^Exibir / }).click();
  await expect(filtros).toHaveCount(0);
  await expect(page.getByText("Sem conexão. Verificando…")).toBeVisible();
  await page.context().setOffline(false);
  await expect(page.getByTestId("total-da-lista")).toContainText("Total de 31 orçamentos");

  await selecionarNaLista(page, info);
  await page.getByRole("button", { name: "Selecionar 30 de 31", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("30 selecionados");
  const enviar = page.getByTestId("rodape-tarefa").getByRole("button", { name: "Enviar e-mails", exact: true });
  await enviar.dblclick();
  expect(envios).toBe(0);
  const pergunta = page.getByRole("dialog", { name: "Enviar e-mails de 30 orçamentos?" });
  // o segundo toque cai fora da pergunta (e a fecha) ou no botão dela, que ainda não aceita
  if (await pergunta.isHidden()) await enviar.click();
  await pergunta.getByRole("button", { name: "Enviar e-mails", exact: true }).dblclick();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Orçamentos"); // saiu da seleção
  expect(envios).toBe(1);
});
