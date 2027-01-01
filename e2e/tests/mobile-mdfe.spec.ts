import { expect, test } from "@playwright/test";
import { DIA_FISCAL } from "./datas";
import { confirmarEnvio } from "./helpers/confirmar-envio";
import { apiLogada, cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { configFiscal } from "./helpers/nfse";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// MDFE-01: MDF-e (modelo 58) da carga de entrega. A API do E2E roda com NITROUS_FISCAL_EMISSOR=simulado: nada vai à SEFAZ e o
// manifesto sai «simulado», sem valor fiscal (o motor de verdade tem os testes Go contra um SVRS falso). Roda também nos perfis de toque.

test("MDF-e da carga: emitir pela carga, conferir na lista, condutor, encerrar, cancelar e quem não tem acesso", async ({ page, browser }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque: touch, celular } = perfil(info);
  const minimo = touch ? 44 : 0;
  const sufixo = `${info.project.name}.${Date.now().toString(36)}`;
  const email = emailUnico("mdfe", info);
  const leitor = emailUnico("mdfe.ver", info);
  await cadastrarEmpresa(page, `Mercado MDFe ${sufixo}`, email, { nome: "Admin MDFe" });
  const { cabecalho: headers, get, post, put } = await apiLogada(page.request, email);

  // ---- preparo: loja fiscal, cliente com endereço, produto, duas vendas com NF-e autorizada (simulada) e duas cargas ----
  await put("/fiscal/config", configFiscal("Mercado MDFe Ltda", "Mercado MDFe"));
  const lojaId = (await get("/lojas"))[0].id as string;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const unidades = (await get("/unidades")) as { id: string; sigla: string }[];
  const item = (await post("/produtos", {
    nome: "Arroz MDFe", ncm: "10063021", origem: 0, unidade_id: unidades.find((u) => u.sigla === "UN")!.id, custo: "10,00",
    precos: [{ tabela_id: tabela, valor: "20.00" }], lojas: [{ loja_id: lojaId, atual: "500" }],
  })).id as string;
  const cli = (await post("/clientes", {
    tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1,
    enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP" }],
  })).id as string;
  const formas = (await get("/formas-pagamento")) as { id: string }[];
  const faturar = (await post("/situacoes-pedido/venda", { nome: "Faturar MDFe", cor: "verde", lanca_estoque: true, nota_produto: "emitir" })).id as string;
  const vendaComNota = async () => {
    const v = await post("/vendas", { cliente_id: cli, data: DIA_FISCAL, itens: [{ item_id: item, quantidade: "2" }], parcelas: [{ vencimento: DIA_FISCAL, valor: "40,00", forma_id: formas[0]!.id }] });
    await put(`/vendas/${v.id}/situacao`, { situacao_id: faturar });
    return v as { id: string };
  };
  const func = (await post("/funcionarios", { nome: "Diego Entregador", cpf: "52998224725", lojas: [lojaId], acesso: { permitir: false } })).id as string;
  const conta = (await post("/financeiro/contas-bancarias", { nome: "Caixa Diego", saldo_inicial: "0" })).id as string;
  const entregue = (await post("/situacoes-pedido/venda", { nome: "Entregue", cor: "azul", lanca_estoque: true, lanca_financeiro: true })).id as string;
  await put("/entregas/config", { situacao_entregue_id: entregue, entregadores: [{ funcionario_id: func, conta_id: conta }] });
  // o veículo é o das entregas (ENT-02); no começo sem tara e capacidade, para conferir o aviso
  const veic = await post("/entregas/veiculos", { placa: "ABC1D23", uf: "SP", entregador_id: func });
  const montarCarga = async () => {
    const v = await vendaComNota();
    const c = await post("/entregas", { entregador_id: func, veiculo_id: veic.id, paradas: [{ pedido_id: v.id, receber: false }] });
    await put(`/entregas/${c.id}/separacao`, { conferida_papel: true });
    return c as { id: string; numero: number };
  };
  const carga1 = await montarCarga();
  const carga2 = await montarCarga();
  const grupoVer = (await post("/grupos-acesso", { nome: "Só vê entregas MDFe", permissoes: ["vendas.entregas.ver"] })).id as string;
  await post("/funcionarios", { nome: "Leitor MDFe", email: leitor, lojas: [lojaId], acesso: { permitir: true, grupo_id: grupoVer, senha: SENHA } });

  // ---- pela carga: sem veículo, cadastra o veículo ali mesmo e emite ----
  await page.goto("/vendas/entregas");
  await page.getByTestId("entrega-linha").filter({ hasText: `nº ${carga1.numero}` }).first().click();
  await expect(page.getByTestId("entrega-detalhe")).toBeVisible();
  await expect(page.getByTestId("mdfe-carga")).toContainText("ainda não emitido");
  await page.getByTestId("mdfe-emitir-abrir").click();
  await expect(page.getByTestId("mdfe-emitir")).toBeVisible();
  await expect(page.getByTestId("mdfe-homologacao")).toBeVisible();
  await expect(page.getByTestId("mdfe-municipios")).toContainText(/SÃO PAULO - SP/i);
  await expect(page.getByTestId("mdfe-emitir-confirmar")).toBeDisabled();
  await expect(page.getByTestId("mdfe-veiculo-incompleto")).toBeVisible(); // o veículo da carga ainda sem tara e capacidade
  await page.getByRole("dialog").getByRole("button", { name: "Cancelar", exact: true }).click(); // o «Cancelar a carga» da página fica atrás do modal
  await put(`/entregas/veiculos/${veic.id}`, { placa: "ABC1D23", uf: "SP", entregador_id: func, tara_kg: 1800, capacidade_kg: 1200, tipo_rodado: "05", tipo_carroceria: "02" });
  await page.getByTestId("mdfe-emitir-abrir").click();
  await expect(page.getByTestId("mdfe-veiculo")).toHaveValue(veic.id); // o veículo da carga vem escolhido
  await expect(page.getByTestId("mdfe-percurso")).toBeVisible();
  await page.getByTestId("mdfe-peso").fill("12,5");
  if (celular) {
    // girar o aparelho mantém a carga aberta e o MDF-e em emissão
    const original = page.viewportSize()!;
    await page.setViewportSize({ width: 844, height: 390 });
    await expect(page.getByTestId("mdfe-emitir")).toBeVisible();
    await expect(page.getByTestId("mdfe-peso")).toHaveValue("12,5");
    await page.setViewportSize(original);
    await expect(page.getByTestId("mdfe-peso")).toHaveValue("12,5");
  }
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo, formularios: true });
  await page.getByTestId("mdfe-emitir-confirmar").click();
  if (celular) {
    // CEL-15B: ações fiscais irreversíveis confirmam no celular com trava de 500 ms
    await confirmarEnvio(page, /^Emitir o MDF-e da carga nº/, "Emitir MDF-e");
  }
  await expect(page.getByTestId("mdfe-emitir")).toHaveCount(0);
  await expect(page.getByTestId("mdfe-carga")).toContainText("Autorizado");
  await expect(page.getByTestId("mdfe-emitir-abrir")).toHaveCount(0); // a carga já tem MDF-e ativo

  // ---- lista de MDF-e ----
  await page.goto("/fiscal/mdfe");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("MDF-e");
  await expect(page.getByTestId("mdfe-homologacao")).toBeVisible();
  const linha = page.getByTestId("mdfe-linha").first();
  await expect(linha).toHaveAttribute("data-status", "autorizado");
  await expect(linha).toContainText("ABC1D23");
  await expect(linha).toContainText("simulado");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  const lista = (await get("/fiscal/mdfe")) as { items: { id: string; numero: number; chave: string }[] };
  const id1 = lista.items[0]!.id;
  const pdf = await page.request.get(`/v1/fiscal/mdfe/${id1}/damdfe`, { headers });
  expect(pdf.ok()).toBeTruthy();
  expect((await pdf.body()).subarray(0, 4).toString()).toBe("%PDF");
  if (!touch) {
    const [download] = await Promise.all([page.waitForEvent("download"), linha.getByTestId("mdfe-damdfe").click()]);
    expect(download.suggestedFilename()).toMatch(/damdfe\.pdf$/);
  }

  if (celular) {
    // CEL-15B: no celular tocar na linha abre o detalhe em tela cheia; ações secundárias ficam em «Mais ações» e encerrar/cancelar confirmam (500 ms)
    await linha.click();
    const detalhe = page.getByTestId("mdfe-detalhe");
    await expect(detalhe).toContainText(/SÃO PAULO - SP/i);

    await detalhe.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Incluir condutor" }).click();
    await page.getByLabel("Nome do condutor").fill("Pedro Alves");
    await page.getByLabel("CPF do condutor").fill("111.444.777-35");
    await page.getByTestId("mdfe-acao-confirmar").click();
    await confirmarEnvio(page, /^Incluir o condutor no MDF-e nº/, "Incluir condutor");
    await expect(page.getByTestId("mdfe-acao-confirmar")).toHaveCount(0);
    await expect(detalhe).toContainText("Pedro Alves");

    await detalhe.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Consultar na SEFAZ" }).click();
    await confirmarEnvio(page, /^Consultar o MDF-e nº .* na SEFAZ\?$/, "Consultar");
    await expect(detalhe).toContainText("Autorizado");

    await detalhe.getByTestId("mdfe-encerrar").click();
    await page.getByTestId("mdfe-acao-confirmar").click();
    await confirmarEnvio(page, /^Confirmar encerramento do MDF-e nº/, "Encerrar MDF-e");
    await expect(detalhe).toContainText("Encerrado");
    await expect(detalhe.getByTestId("mdfe-encerrar")).toHaveCount(0);
    await detalhe.getByRole("button", { name: "Voltar" }).click();
    await expect(linha).toHaveAttribute("data-status", "encerrado");
  } else {
    // detalhe: NF-e por município
    await linha.getByTestId("mdfe-ver").click();
    await expect(page.getByTestId("mdfe-detalhe")).toContainText(/SÃO PAULO - SP/i);
    await page.getByRole("button", { name: "Fechar" }).last().click();

    // incluir condutor: valida o CPF e depois registra o evento
    await linha.getByTestId("mdfe-condutor").click();
    await page.getByLabel("Nome do condutor").fill("Pedro Alves");
    await page.getByLabel("CPF do condutor").fill("111.444.777-35");
    await page.getByTestId("mdfe-acao-confirmar").click();
    await expect(page.getByTestId("mdfe-acao-confirmar")).toHaveCount(0);
    await expect(linha).toContainText("Pedro Alves");

    // consultar (simulado) mantém autorizado; encerrar muda a situação e tira as ações
    await linha.getByTestId("mdfe-consultar").click();
    await expect(linha).toHaveAttribute("data-status", "autorizado");
    await linha.getByTestId("mdfe-encerrar").click();
    await page.getByTestId("mdfe-acao-confirmar").click();
    await expect(linha).toHaveAttribute("data-status", "encerrado");
    await expect(linha.getByTestId("mdfe-encerrar")).toHaveCount(0);
    await expect(linha.getByTestId("mdfe-cancelar")).toHaveCount(0);
  }

  // ---- segunda carga: emitir e cancelar (justificativa mínima de 15 caracteres) ----
  const r2 = await post("/fiscal/mdfe", { entrega_id: carga2.id, peso_kg: "8" });
  expect(r2.status).toBe("autorizado");
  await page.goto("/fiscal/mdfe");
  const linha2 = page.getByTestId("mdfe-linha").filter({ hasText: `nº ${r2.numero}` });
  await expect(linha2).toHaveAttribute("data-status", "autorizado");
  if (celular) {
    await linha2.click();
    const detalhe2 = page.getByTestId("mdfe-detalhe");
    await detalhe2.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Cancelar MDF-e" }).click();
    await page.getByLabel("Justificativa").fill("curta");
    await expect(page.getByTestId("mdfe-acao-confirmar")).toBeDisabled();
    await page.getByLabel("Justificativa").fill("Manifesto emitido por engano na carga");
    // com o envio em andamento a folha não fecha
    let liberar!: () => void;
    const resposta = new Promise<void>((r) => { liberar = r; });
    await page.route("**/v1/fiscal/mdfe/*/cancelar", async (route) => {
      await resposta;
      await route.fallback();
    });
    await page.getByTestId("mdfe-acao-confirmar").click();
    await confirmarEnvio(page, /^Confirmar cancelamento do MDF-e nº/, "Cancelar MDF-e");
    await expect(page.getByText("Envio em andamento. Aguarde a resposta para fechar esta janela.")).toBeAttached();
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("mdfe-acao-confirmar")).toBeVisible();
    liberar();
    await expect(detalhe2).toContainText("Cancelado");
    await page.unroute("**/v1/fiscal/mdfe/*/cancelar");
    await detalhe2.getByRole("button", { name: "Voltar" }).click();
    await expect(linha2).toHaveAttribute("data-status", "cancelado");
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Consultar não encerrados" }).click();
    await expect(page.getByTestId("mdfe-nao-encerrados")).toContainText(/simulado/i);
    await page.getByRole("button", { name: "Fechar" }).last().click();
  } else {
    await linha2.getByTestId("mdfe-cancelar").click();
    await page.getByLabel("Justificativa").fill("curta");
    await expect(page.getByTestId("mdfe-acao-confirmar")).toBeDisabled();
    await page.getByLabel("Justificativa").fill("Manifesto emitido por engano na carga");
    await page.getByTestId("mdfe-acao-confirmar").click();
    await expect(linha2).toHaveAttribute("data-status", "cancelado");
    // alerta de não encerrados (no simulado a SEFAZ não é consultada)
    await page.getByTestId("mdfe-nao-encerrados-abrir").click();
    await expect(page.getByTestId("mdfe-nao-encerrados")).toContainText(/simulado/i);
    await page.getByRole("button", { name: "Fechar" }).last().click();
  }
  await page.getByLabel("Buscar MDF-e").fill("ABC1D23");
  await expect(page.getByTestId("mdfe-linha")).toHaveCount(2);

  // ---- quem só vê entregas não vê MDF-e: sem a aba, sem o bloco na carga e a API recusa ----
  const ctx = await contextoDoPerfil(browser, info);
  const outra = await ctx.newPage();
  const l = await outra.request.post("/v1/auth/login", { data: { email: leitor, senha: SENHA } });
  const tok = (await l.json()).access_token as string;
  const h2 = { Authorization: `Bearer ${tok}` };
  expect((await outra.request.get("/v1/fiscal/mdfe", { headers: h2 })).status()).toBe(403);
  expect((await outra.request.post("/v1/fiscal/mdfe", { headers: h2, data: { entrega_id: carga2.id, veiculo_id: veic.id } })).status()).toBe(403);
  await ctx.close();
});
