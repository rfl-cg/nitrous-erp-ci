import { expect, test } from "@playwright/test";
import { MEIO_DIA_FISCAL } from "./datas";
import { destinatarioFiscal } from "./helpers/destinatario";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { xmlNota } from "./helpers/nfe-xml";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CEL-15A: as notas de produto, do consumidor e de compra no celular. Emissor simulado: nada vai à SEFAZ.
// Só as janelas de celular têm estas vistas; computador e tablet seguem cobertos por mobile-fiscal*.spec.ts.

test("notas no celular: lista, rejeitada, página da nota, formulário, compras e importação de XML", async ({ page }, info) => {
  test.skip(!perfil(info).celular, "vista só do celular");
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("cel15a", info);
  await cadastrarEmpresa(page, "Notas Celular", email, { nome: "Admin Notas" });
  const api = await apiLogada(page.request, email);
  await api.put("/fiscal/config", configFiscal("Notas Celular Ltda", "Notas Celular", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES }));
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  const produto = await api.post("/produtos", {
    nome: "Arroz tipo 1 pacote de 5 kg com nome comprido", ncm: "10063021", origem: 0,
    unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", valor_venda: "20,00", lojas: [{ loja_id: lojas[0].id, atual: "500" }],
  });
  await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Cliente do Balcão", razao_social: "Cliente do Balcão Ltda", documento: CADASTRADO, ie: "123456789", tipo_contribuinte: 1,
    enderecos: [{ principal: true, cep: "01001000", logradouro: "Rua do Cadastro", numero: "7", bairro: "Centro", cidade: "São Paulo", uf: "SP" }] });
  const naturezas = await api.get("/fiscal/naturezas?per_page=100");
  const natureza = naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id as string;
  const rascunho = async (nome: string) => (await api.post("/fiscal/nfe", { natureza_id: natureza, destinatario: destinatarioFiscal(nome), itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20,00" }] })) as { id: string; numero: number };
  const autorizada = await rascunho("Mercado Serra Autorizado Ltda");
  expect((await api.post(`/fiscal/nfe/${autorizada.id}/emitir`, {})).status).toBe("autorizada");
  const rejeitada = await rascunho("SIMULAR REJEICAO Ltda");
  expect((await api.post(`/fiscal/nfe/${rejeitada.id}/emitir`, {})).status).toBe("rejeitada");

  const conferir = async (nome: string) => {
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
      await verificaLayout(page, { minimo: 44, navegacao: ".cel-topo, .cel-rodape" });
      await page.screenshot({ path: info.outputPath(`${nome}-${tema}.png`), fullPage: true });
    }
    await aplicarTema(page, "light");
  };

  await test.step("lista: rejeitada no alto, situação em pílulas e «Mais ações»", async () => {
    await page.goto("/fiscal/nfe");
    await expect(page.getByTestId("notas-celular")).toBeVisible();
    const noAlto = page.getByRole("region", { name: "Notas rejeitadas" });
    await expect(noAlto).toContainText(`nº ${rejeitada.numero}`);
    await expect(page.getByTestId("linha-nota-55")).toHaveCount(2);
    await conferir("lista");
    await page.getByRole("button", { name: "Autorizada", exact: true }).click();
    await expect(noAlto).toHaveCount(0);
    await expect(page.getByTestId("linha-nota-55")).toHaveCount(1);
    await expect(page.getByTestId("linha-nota-55")).toContainText("Mercado Serra Autorizado Ltda");
    await page.getByRole("button", { name: "Todas", exact: true }).click();
    await page.getByRole("button", { name: "Mais ações" }).click();
    await expect(page.getByTestId("nova-55")).toBeVisible();
    await expect(page.getByTestId("selecionar-notas")).toBeVisible();
    await page.keyboard.press("Escape");
  });

  await test.step("rejeitada: o que aconteceu e o botão que abre a correção", async () => {
    await page.getByRole("region", { name: "Notas rejeitadas" }).getByTestId("linha-nota-55").click();
    await expect(page.getByTestId("nota-celular")).toBeVisible();
    await expect(page.getByTestId("aviso-rejeitada")).toContainText("778");
    await expect(page.getByTestId("situacao-nota")).toContainText("Rejeitada");
    await conferir("rejeitada");
    await page.getByTestId("corrigir-nota").click();
    await expect(page).toHaveURL(new RegExp(`/fiscal/nfe/${rejeitada.id}/editar`));
    await expect(page.getByTestId("nota-form-celular")).toBeVisible();
  });

  await test.step("autorizada: compartilhar no pé, demais ações em «Mais ações» e seções recolhíveis", async () => {
    await page.goto(`/fiscal/nfe/${autorizada.id}`);
    await expect(page.getByTestId("situacao-nota")).toContainText("Autorizada");
    await page.getByTestId("compartilhar-nota").click();
    await expect(page.getByTestId("enviar-email")).toBeVisible();
    await expect(page.getByTestId("copiar-link")).toBeVisible();
    await page.keyboard.press("Escape");
    await page.getByTestId("menu-editar").click();
    await expect(page.getByTestId("cancelar-nota")).toBeVisible();
    await expect(page.getByTestId("carta-correcao")).toBeVisible();
    await page.keyboard.press("Escape");
    await page.locator("summary", { hasText: "Detalhes e resposta da Sefaz" }).click();
    await expect(page.getByTestId("link-danfe")).toBeVisible();
    await conferir("autorizada");
  });

  await test.step("formulário: partes, item em folha, giro sem perder o digitado e pergunta antes de sair", async () => {
    await page.goto("/fiscal/nfe/novo");
    await expect(page.getByTestId("nota-form-celular")).toBeVisible();
    await page.getByTestId("natureza").selectOption(natureza);
    await page.getByRole("tab", { name: /^Produtos/ }).click();
    await page.getByTestId("item-manual").click();
    await page.getByLabel("Descrição do item 1").fill("Frete de montagem");
    await page.getByLabel("Quantidade do item 1").fill("2");
    await page.getByLabel("Valor do item 1").fill("15,00");
    await conferir("item");
    await page.getByRole("button", { name: "Concluir", exact: true }).click();
    const linha = page.getByTestId("linha-produto-nota");
    await expect(linha).toContainText("Frete de montagem");
    await expect(linha).toContainText("Quantidade");
    await expect(linha).toContainText("30,00");
    await conferir("formulario");

    // o aparelho deitado mostra a vista do tablet; em pé de novo, o digitado continua
    const emPe = page.viewportSize()!;
    await page.setViewportSize({ width: 844, height: 390 });
    await expect(page.getByTestId("nota-form-celular")).toHaveCount(0);
    await expect(page.getByLabel("Descrição do item 1")).toHaveValue("Frete de montagem");
    await page.setViewportSize(emPe);
    await expect(page.getByTestId("linha-produto-nota")).toContainText("Frete de montagem");

    await page.getByRole("button", { name: "Voltar", exact: true }).click();
    const pergunta = page.getByRole("dialog");
    await expect(pergunta).toBeVisible();
    await expect(pergunta).toContainText("Sair sem salvar?");
    await pergunta.getByRole("button", { name: "Continuar editando" }).click();
    await expect(pergunta).toHaveCount(0);
    await expect(page).toHaveURL(/\/fiscal\/nfe\/novo$/);
    // a NF-e exige o destinatário: o salvar leva à parte do campo recusado, sem sair da tela
    await page.getByTestId("salvar-nota").click();
    await expect(page.getByRole("tab", { name: /^Destinatário.*campo a corrigir/ })).toHaveAttribute("aria-selected", "true");
    await expect(page).toHaveURL(/\/fiscal\/nfe\/novo$/);
    await page.getByLabel("Buscar cliente ou fornecedor").fill("Cliente do Balcão");
    await page.getByRole("option", { name: /Cliente do Balcão/ }).first().click();
    await page.getByTestId("salvar-nota").click();
    await expect(page).toHaveURL(/\/fiscal\/nfe\/[0-9a-f-]{36}$/);
    await expect(page.getByTestId("situacao-nota")).toContainText("Rascunho");
  });

  await test.step("importar XML: seletor de arquivos e volta", async () => {
    await page.goto("/fiscal/importar-xml");
    await expect(page.getByTestId("importar-xml-celular")).toContainText("Selecionar arquivos");
    await conferir("importar-xml");
  });

  await test.step("notas de compra: importar, abrir a nota em folha e ver as ações", async () => {
    await page.clock.setFixedTime(MEIO_DIA_FISCAL); // a lista abre no mês do XML
    await page.goto("/fiscal/notas-compras");
    await expect(page.getByTestId("notas-compras-celular")).toBeVisible();
    await page.getByTestId("arquivos-compras").setInputFiles([{ name: "alfa.xml", mimeType: "text/xml", buffer: Buffer.from(xmlNota("22333444000181", "Alfa Distribuidora Ltda", CNPJ_LOJA, "Notas Celular Ltda", 7001)) }]);
    await expect(page.getByTestId("resultado-importacao")).toContainText("1 importado,");
    const linha = page.getByTestId("linha-nota-compra").filter({ hasText: "Alfa Distribuidora Ltda" });
    await expect(linha).toContainText("nº 7001");
    await conferir("compras");
    await linha.click();
    await expect(page.getByRole("dialog", { name: "Nota nº 7001" })).toBeVisible();
    await expect(page.getByTestId("gerar-compra")).toBeVisible();
    await expect(page.getByTestId("manifestar")).toBeVisible();
    await conferir("compra-aberta");
  });
});

// Consultas de CNPJ e CEP simuladas (a Receita não conhece nenhum); CNPJs fictícios e válidos.
const CADASTRADO = "50200500000145"; // cliente e transportadora com cadastro
const OUTRO_DESTINATARIO = "50200200000166";
const OUTRA_TRANSPORTADORA = "50200300000192";

test("notas no celular: cadastro que sobrevive ao giro, campo rejeitado, ambiente nos envios e envio que não se repete", async ({ page }, info) => {
  test.skip(!perfil(info).celular, "vista só do celular");
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await page.route("**/v1/consultas/cnpj/*", (r) => r.fulfill(respostaProblema(404, "Não encontrado", { type: null, detail: "Cadastro não encontrado." })));
  await page.route("**/v1/consultas/cep/*", (r) => r.fulfill(respostaProblema(404, "Não encontrado", { type: null, detail: "CEP não encontrado." })));
  const email = emailUnico("cel15a-envios", info);
  await cadastrarEmpresa(page, "Envios Celular", email, { nome: "Admin Envios" });
  const api = await apiLogada(page.request, email);
  const fiscal = configFiscal("Envios Celular Ltda", "Envios Celular", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES });
  await api.put("/fiscal/config", fiscal);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  const produto = await api.post("/produtos", {
    nome: "Caneca esmaltada 300 ml", ncm: "10063021", origem: 0,
    unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", valor_venda: "20,00", lojas: [{ loja_id: lojas[0].id, atual: "500" }],
  });
  const endereco = { principal: true, cep: "01001000", logradouro: "Rua do Cadastro", numero: "7", bairro: "Centro", cidade: "São Paulo", uf: "SP" };
  await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Cliente Giro", razao_social: "Cliente Giro Ltda", documento: CADASTRADO, ie: "123456789", tipo_contribuinte: 1, enderecos: [endereco] });
  await api.post("/transportadoras", { tipo_pessoa: "PJ", nome: "Transportes Giro", razao_social: "Transportes Giro Ltda", documento: CADASTRADO });
  const naturezas = await api.get("/fiscal/naturezas?per_page=100");
  const natureza = naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id as string;
  const rascunho = async (nome: string) => (await api.post("/fiscal/nfe", { natureza_id: natureza, destinatario: destinatarioFiscal(nome), itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20,00" }] })) as { id: string; numero: number };

  // envios à Sefaz que a tela fez (para provar que não saem duas vezes)
  const envios: string[] = [];
  page.on("request", (r) => {
    const caminho = new URL(r.url()).pathname;
    if (r.method() === "POST" && /\/v1\/fiscal\/nfe\/(.+\/)?(emitir|emitir-lote|cancelar|carta-correcao|inutilizar)$/.test(caminho)) envios.push(caminho.split("/").pop()!);
  });
  const quantos = (acao: string) => envios.filter((e) => e === acao).length;

  const emPe = page.viewportSize()!;
  const deitar = async () => {
    await page.setViewportSize({ width: 844, height: 390 });
    await expect(page.locator("html")).not.toHaveAttribute("data-ui", "celular");
  };
  const levantar = async () => {
    await page.setViewportSize(emPe);
    await expect(page.locator("html")).toHaveAttribute("data-ui", "celular");
  };
  const pergunta = (titulo: string) => page.getByRole("dialog", { name: titulo });

  await test.step("destinatário e transportadora do cadastro: depois do giro, trocar o CNPJ limpa nome, endereço e vínculo", async () => {
    await page.goto("/fiscal/nfe/novo");
    await page.getByTestId("natureza").selectOption(natureza);
    await page.getByRole("tab", { name: /^Destinatário/ }).click();
    await page.getByLabel("Buscar cliente ou fornecedor").fill("Cliente Giro");
    await page.getByRole("option", { name: /Cliente Giro/ }).first().click();
    await page.getByRole("button", { name: "Editar", exact: true }).click();
    await expect(page.getByLabel("Razão social do destinatário")).toHaveValue("Cliente Giro Ltda");
    await expect(page.getByLabel("Logradouro", { exact: true })).toHaveValue("Rua do Cadastro");
    await deitar();
    await levantar();
    await page.getByLabel("CPF ou CNPJ do destinatário").fill(OUTRO_DESTINATARIO);
    await expect(page.getByLabel("Razão social do destinatário")).toHaveValue("");
    await expect(page.getByLabel("Logradouro", { exact: true })).toHaveValue("");

    await page.getByRole("tab", { name: /^Transporte/ }).click();
    await page.getByLabel("Buscar transportadora").fill("Transportes Giro");
    await page.getByRole("option", { name: /Transportes Giro/ }).first().click();
    await expect(page.getByRole("button", { name: "Limpar transportadora" })).toBeVisible();
    await deitar();
    await levantar();
    await page.getByLabel("CNPJ da transportadora").fill(OUTRA_TRANSPORTADORA);
    await expect(page.getByLabel("Razão social da transportadora")).toHaveValue("");
    await expect(page.getByRole("button", { name: "Limpar transportadora" })).toHaveCount(0);
    await page.getByLabel("Razão social da transportadora").fill("Transportadora Digitada Ltda");

    await page.getByRole("tab", { name: /^Destinatário/ }).click();
    await page.getByLabel("Razão social do destinatário").fill("Destinatário Digitado Ltda");
    await page.getByRole("tab", { name: /^Produtos/ }).click();
    await page.getByTestId("item-manual").click();
    await page.getByLabel("Descrição do item 1").fill("Frete de montagem");
    await page.getByLabel("Valor do item 1").fill("15,00");
    await page.getByRole("button", { name: "Concluir", exact: true }).click();

    // nota nova: a pergunta diz o ambiente configurado na loja
    await page.getByTestId("salvar-emitir-nota").click();
    await expect(pergunta("Emitir a nota?")).toContainText("Ambiente: Homologação");
    await pergunta("Emitir a nota?").getByRole("button", { name: "Cancelar", exact: true }).click();
    await expect(pergunta("Emitir a nota?")).toHaveCount(0);
    await page.getByTestId("salvar-nota").click();
    await expect(page).toHaveURL(/\/fiscal\/nfe\/[0-9a-f-]{36}$/);
    const gravada = await api.get(`/fiscal/nfe/${page.url().split("/").pop()}`);
    expect(gravada.destinatario.pessoa_id ?? "").toBe("");
    expect(gravada.destinatario.nome).toBe("Destinatário Digitado Ltda");
    expect(gravada.destinatario.documento).toBe(OUTRO_DESTINATARIO);
    expect(gravada.transporte.transportadora_id ?? "").toBe("");
    expect(gravada.transporte.nome).toBe("Transportadora Digitada Ltda");
    expect(gravada.transporte.documento).toBe(OUTRA_TRANSPORTADORA);
    expect(envios).toEqual([]);
  });

  await test.step("rejeitada: «Corrigir a nota» abre o campo do NCM, e girar não confere nem reabre de novo", async () => {
    const rejeitada = await rascunho("SIMULAR REJEICAO Ltda");
    expect((await api.post(`/fiscal/nfe/${rejeitada.id}/emitir`, {})).status).toBe("rejeitada");
    let conferencias = 0;
    page.on("request", (r) => {
      if (new URL(r.url()).pathname.endsWith("/conferir")) conferencias++;
    });
    await page.goto(`/fiscal/nfe/${rejeitada.id}`);
    await page.getByTestId("corrigir-nota").click();
    await expect(page.getByTestId("rejeicao-no-formulario")).toContainText("NCM inexistente");
    const janela = page.getByRole("dialog", { name: "Tributação do item 1" });
    await expect(janela).toContainText("O NCM do item não existe");
    await expect(janela.getByLabel("NCM do item")).toBeFocused();
    await janela.getByRole("button", { name: "Concluir", exact: true }).click();
    await expect(janela).toHaveCount(0);
    await deitar();
    await levantar();
    await expect(page.getByTestId("nota-form-celular")).toBeVisible();
    await expect(page.getByRole("dialog")).toHaveCount(0);
    expect(conferencias).toBe(1);
  });

  await test.step("rejeição sem campo certo: o retorno fica no alto e nenhum campo é marcado", async () => {
    const semCampo = await rascunho("SIMULAR REJEICAO DESCONHECIDA Ltda");
    expect((await api.post(`/fiscal/nfe/${semCampo.id}/emitir`, {})).status).toBe("rejeitada");
    await page.goto(`/fiscal/nfe/${semCampo.id}`);
    await page.getByTestId("corrigir-nota").click();
    await expect(page.getByTestId("rejeicao-no-formulario")).toContainText("Falha no Schema");
    await expect(page.getByTestId("nota-form-celular")).toBeVisible();
    await expect(page.locator(".has-error").filter({ hasText: "Schema" })).toHaveCount(0);
    await expect(page.getByRole("dialog")).toHaveCount(0);
  });

  const emitir = async (id: string) => {
    await page.goto(`/fiscal/nfe/${id}`);
    await page.getByTestId("emitir-nota").click();
    await expect(pergunta("Emitir a nota?")).toContainText("Ambiente: Homologação");
  };
  let autorizada = "";

  await test.step("emitir: cancelar a pergunta não envia, e o toque duplo envia uma vez", async () => {
    const nota = await rascunho("Mercado Serra Autorizado Ltda");
    await emitir(nota.id);
    await pergunta("Emitir a nota?").getByRole("button", { name: "Cancelar", exact: true }).click();
    await expect(pergunta("Emitir a nota?")).toHaveCount(0);
    expect(quantos("emitir")).toBe(0);
    let soltar = () => {};
    const presa = new Promise<void>((ok) => (soltar = ok));
    await page.route(`**/v1/fiscal/nfe/${nota.id}/emitir`, async (r) => {
      await presa;
      await r.continue();
    });
    await page.getByTestId("emitir-nota").click();
    await pergunta("Emitir a nota?").getByRole("button", { name: "Emitir nota", exact: true }).click();
    await expect(page.getByTestId("emitir-nota")).toContainText("Enviando à Sefaz…");
    await page.getByTestId("emitir-nota").click({ force: true });
    await expect(pergunta("Emitir a nota?")).toHaveCount(0);
    soltar();
    await expect(page.getByTestId("situacao-nota")).toContainText("Autorizada");
    expect(quantos("emitir")).toBe(1);
    autorizada = nota.id;
  });

  await test.step("emitir: a resposta que se perde não deixa enviar de novo", async () => {
    const nota = await rascunho("Padaria Central Ltda");
    await page.route(`**/v1/fiscal/nfe/${nota.id}/emitir`, async (r) => {
      await r.fetch();
      await r.abort();
    });
    await emitir(nota.id);
    await pergunta("Emitir a nota?").getByRole("button", { name: "Emitir nota", exact: true }).click();
    await expect(page.getByTestId("situacao-nota")).toContainText("Autorizada");
    await expect(page.getByTestId("emitir-nota")).toHaveCount(0);
    expect(quantos("emitir")).toBe(2);
  });

  await test.step("carta de correção: resposta perdida, giro e novo toque não criam outra carta", async () => {
    await page.goto(`/fiscal/nfe/${autorizada}`);
    await page.getByTestId("menu-editar").click();
    await page.getByTestId("carta-correcao").click();
    await expect(page.getByTestId("ambiente-envio")).toHaveText("Ambiente: Homologação (sem valor fiscal).");
    await page.route("**/carta-correcao", async (r) => {
      await r.fetch();
      await r.abort();
    });
    await page.getByTestId("texto-carta").fill("Corrige o complemento do endereço de entrega.");
    await page.getByTestId("enviar-carta").click();
    await expect(page.getByTestId("enviar-carta")).toHaveText("Enviar carta");
    await expect(page.getByTestId("texto-carta")).toHaveValue("Corrige o complemento do endereço de entrega.");
    await deitar();
    await page.getByTestId("enviar-carta").click();
    await expect(page.getByRole("dialog")).toContainText("Esta carta de correção já está registrada");
    await levantar();
    await page.getByTestId("enviar-carta").click();
    await expect(page.getByRole("dialog", { name: /^Carta de correção/ })).toContainText("Esta carta de correção já está registrada");
    expect(quantos("carta-correcao")).toBe(1);
    expect(await api.get(`/fiscal/nfe/${autorizada}/cartas`)).toHaveLength(1);
  });

  await test.step("cancelamento: a folha diz o ambiente e a nota fica cancelada", async () => {
    await page.goto(`/fiscal/nfe/${autorizada}`);
    await page.getByTestId("menu-editar").click();
    await page.getByTestId("cancelar-nota").click();
    await expect(page.getByTestId("ambiente-envio")).toHaveText("Ambiente: Homologação (sem valor fiscal).");
    await page.getByTestId("justificativa-cancelamento").fill("Pedido cancelado pelo cliente antes da entrega");
    await page.getByTestId("confirmar-cancelamento").click();
    await expect(page.getByTestId("situacao-nota")).toContainText("Cancelada");
    expect(quantos("cancelar")).toBe(1);
  });

  await test.step("inutilização: pergunta com série, faixa, quantidade e ambiente antes de enviar", async () => {
    await page.goto("/fiscal/nfe");
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByTestId("abrir-inutilizar").click();
    await page.getByTestId("inutilizar-inicial").fill("900");
    await page.getByTestId("inutilizar-final").fill("901");
    await page.getByTestId("inutilizar-justificativa").fill("Numeração pulada por falha do sistema");
    await page.getByTestId("confirmar-inutilizacao").click();
    const confirmacao = pergunta("Inutilizar a numeração da NF-e?");
    await expect(confirmacao).toContainText("Ambiente: Homologação");
    await expect(confirmacao).toContainText("Série 1, números 900 a 901 (2 números). Esta ação não pode ser desfeita.");
    await confirmacao.getByRole("button", { name: "Cancelar", exact: true }).click();
    await expect(confirmacao).toHaveCount(0);
    expect(quantos("inutilizar")).toBe(0);
    await page.getByTestId("confirmar-inutilizacao").click();
    await confirmacao.getByRole("button", { name: "Inutilizar numeração", exact: true }).click();
    await expect(page.getByText("Numeração inutilizada", { exact: true })).toBeVisible();
    expect(quantos("inutilizar")).toBe(1);
  });

  await test.step("lote com ambientes misturados: a pergunta diz quantas notas há em cada um", async () => {
    await api.put("/fiscal/config", { ...fiscal, nfe: { ...fiscal.nfe, ambiente: 1 } });
    await rascunho("Comercial Produção Ltda");
    await page.goto("/fiscal/nfe");
    await page.getByRole("button", { name: "Rascunho", exact: true }).click();
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByTestId("selecionar-notas").click();
    await page.getByRole("button", { name: /^Selecionar todas/ }).click();
    await page.getByTestId("emitir-selecionadas").click();
    const confirmacao = page.getByRole("dialog", { name: /^Emitir as \d+ notas selecionadas\?$/ });
    await expect(confirmacao).toContainText(/Ambientes: 1 em Produção, \d+ em Homologação\./);
    await confirmacao.getByRole("button", { name: "Cancelar", exact: true }).click();
    await expect(confirmacao).toHaveCount(0);
    expect(quantos("emitir-lote")).toBe(0);
  });
});
