import { expect, test, type Browser, type Locator, type Page, type Route } from "@playwright/test";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { abrirParte } from "./helpers/cadastro";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { parteDaNota } from "./helpers/nota-celular";
import { configFiscal } from "./helpers/nfse";
import { destinatarioFiscal, enderecoDestinatario } from "./helpers/destinatario";

// CNPJ-62, revisão: o que a consulta (ou o cadastro escolhido) preenche é desfeito quando o número sai, o digitado fica, e consulta lenta ou
// que falha não perde nada. Consultas de CNPJ e CEP simuladas (page.route); CNPJs fictícios e válidos.
const NORTE = "50200200000166";
const SUL = "50200300000192";
const LESTE = "50200400000119";
const OESTE = "50200500000145"; // cliente e transportadora já cadastrados
const FORA = "50200600000171"; // a Receita não conhece
const FORNEC = "50200700000106"; // fornecedor já cadastrado
const NOMES: Record<string, string> = { [NORTE]: "NORTE", [SUL]: "SUL", [LESTE]: "LESTE", [OESTE]: "OESTE", [FORNEC]: "FORNECEDOR" };
const CEP_SEM_RESPOSTA = "69999999";
const CEP_MUDO = "68888888"; // a rede engole o pedido: nunca responde

const receita = (cnpj: string) => ({
  cnpj, razao_social: `FILIAL ${NOMES[cnpj]} DE TESTE LTDA`, nome_fantasia: `LOJA ${NOMES[cnpj]}`, situacao: "ATIVA", cnae: "4761003", email: "", telefone: "",
  endereco: { cep: "40020000", logradouro: "RUA DA ALFANDEGA", numero: "120", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA", codigo_ibge: "2927408" },
});
const endereco = (cep: string) => ({ cep, logradouro: "Avenida do CEP", complemento: "", bairro: "Centro", cidade: "Feira de Santana", uf: "BA", codigo_ibge: "2910800" });

/** Cola um texto no campo como o navegador faz (o preenchimento direto não dispara `paste`). */
const colar = (campo: Locator, texto: string) =>
  campo.evaluate((el, t) => {
    const dados = new DataTransfer();
    dados.setData("text", t);
    el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dados, bubbles: true, cancelable: true }));
  }, texto);

test.describe.serial("CNPJ: desfazer só o que foi preenchido", () => {
  let page: Page;
  let h: Record<string, string>;
  /** Consultas de CEP presas até o teste soltar (fonte lenta). */
  const presas: (() => void)[] = [];
  let cepLento = false;

  const campo = (nome: string) => page.getByRole("textbox", { name: nome, exact: true });
  const criar = async (rota: string, data: object) => {
    const r = await page.request.post("/v1/" + rota, { headers: h, data });
    expect(r.ok(), await r.text()).toBeTruthy();
    return r.json();
  };
  const lojas = async () => (await (await page.request.get("/v1/lojas/gestao", { headers: h })).json()) as { nome: string; cnpj?: string; cep: string; logradouro: string }[];
  const novaLoja = async () => {
    await page.goto("/configuracoes/lojas");
    await page.getByRole("button", { name: "Nova loja", exact: true }).click();
    const janela = page.getByRole("dialog", { name: "Nova loja" });
    return { janela, cnpj: janela.getByLabel("CNPJ", { exact: true }), nome: janela.getByTestId("cfg-nova-nome"), itens: janela.getByTestId("nl-item") };
  };

  test.beforeAll(async ({ browser }: { browser: Browser }) => {
    const info = test.info();
    const ctx = await contextoDoPerfil(browser, info, { desktop: true, reducedMotion: "reduce" });
    await ctx.route("**/v1/consultas/cnpj/*", (r) => {
      const cnpj = new URL(r.request().url()).pathname.split("/").pop()!;
      if (!NOMES[cnpj]) return r.fulfill(respostaProblema(404, "Não encontrado", { type: null, detail: "Cadastro não encontrado." }));
      return r.fulfill({ json: receita(cnpj) });
    });
    await ctx.route("**/v1/consultas/cep/*", async (r: Route) => {
      const cep = new URL(r.request().url()).pathname.split("/").pop()!;
      if (cepLento) await new Promise<void>((ok) => presas.push(ok));
      if (cep === CEP_MUDO) return;
      if (cep === CEP_SEM_RESPOSTA) return r.fulfill(respostaProblema(404, "Não encontrado", { type: null, detail: "CEP não encontrado." }));
      return r.fulfill({ json: endereco(cep) });
    });
    page = await ctx.newPage();
    const email = emailUnico("cnpj62d", info);
    await cadastrarEmpresa(page, "CNPJ Desfaz", email);
    const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    h = { Authorization: `Bearer ${(await login.json()).access_token}` };
    await criar("fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Cadastrado", razao_social: "Fornecedor Cadastrado Ltda", documento: FORNEC });
    await criar("transportadoras", { tipo_pessoa: "PJ", nome: "Transportes Cadastrada", razao_social: "Transportes Cadastrada Ltda", documento: OESTE });
    await criar("clientes", {
      tipo_pessoa: "PJ", nome: "Cliente Cadastrado", razao_social: "Cliente Cadastrado Ltda", documento: OESTE, ie: "123456789", im: "998877", tipo_contribuinte: 1,
      enderecos: [{ principal: true, cep: "44001000", logradouro: "Rua do Cadastro", numero: "7", complemento: "Sala 2", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }],
    });
  });
  test.afterAll(async () => page.context().close());

  test("Nova loja: o nome de um CNPJ trocado sai, e o do campo entra na lista colada", async () => {
    const { janela, cnpj, nome, itens } = await novaLoja();
    await cnpj.fill(NORTE);
    await expect(nome).toHaveValue("Loja Norte");
    await cnpj.fill(FORA);
    await expect(janela.getByTestId("cnpj-status")).toContainText("não encontrado");
    await expect(nome).toHaveValue("");
    // o que a pessoa escreveu fica
    await nome.fill("Nome que eu quis");
    await cnpj.fill(SUL);
    await expect(janela.getByTestId("cfg-nova-auto-0")).toHaveText("FILIAL SUL DE TESTE LTDA");
    await expect(nome).toHaveValue("Nome que eu quis");
    await colar(cnpj, `${LESTE}\n${FORNEC}`);
    await expect(itens).toHaveCount(3);
    await expect(itens.nth(0).getByTestId("nl-item-nome")).toHaveValue("Nome que eu quis");
    for (let n = 0; n < 3; n++) await itens.first().getByRole("button", { name: /^Remover / }).click();
    await expect(itens).toHaveCount(0);
    await expect(cnpj).toHaveValue("");
    await expect(nome).toHaveValue("");
  });

  test("Nova loja sem CNPJ: o CEP digitado não se perde com a consulta lenta nem com ela falhando", async () => {
    for (const [loja, cep, rua] of [["Depósito Lento", "44001000", "Avenida do CEP"], ["Depósito Sem Rua", CEP_SEM_RESPOSTA, ""]] as const) {
      const { janela, nome } = await novaLoja();
      await janela.getByTestId("nl-sem-cnpj").click();
      await nome.fill(loja);
      cepLento = true;
      await janela.getByTestId("cfg-nova-cep").fill(cep);
      await janela.getByTestId("cfg-nova-cep").press("Enter");
      // duas consultas presas: a do campo e a de quem está salvando
      await expect.poll(() => presas.length).toBe(2);
      await expect(janela).toBeVisible();
      cepLento = false;
      presas.splice(0).forEach((solta) => solta());
      await expect(janela).toBeHidden();
      const criada = (await lojas()).find((l) => l.nome === loja)!;
      expect(criada.cep).toBe(cep);
      expect(criada.logradouro).toBe(rua);
    }
    const { janela, nome } = await novaLoja();
    await janela.getByTestId("nl-sem-cnpj").click();
    await nome.fill("Depósito Curto");
    await janela.getByTestId("cfg-nova-cep").fill("4400");
    await janela.getByTestId("cfg-nova-salvar").click();
    await expect(janela).toContainText("CEP incompleto");
  });

  test("lista colada: falha de uma mantém a janela; fechar pede confirmação", async () => {
    let posts = 0;
    const recusaASegunda = (r: Route) => {
      if (r.request().method() !== "POST") return r.continue();
      posts++;
      return posts === 2 ? r.fulfill(respostaProblema(422, "Limite do plano", { detail: "Seu plano não permite mais lojas." })) : r.continue();
    };
    const { janela, cnpj, itens } = await novaLoja();
    await page.route(/\/v1\/lojas$/, recusaASegunda);
    await colar(cnpj, `${NORTE}\n${SUL}\n${LESTE}`);
    await expect(janela.getByTestId("nl-item-nome")).toHaveCount(3);
    await janela.getByTestId("cfg-nova-salvar").click();
    await expect(itens).toHaveCount(1);
    await expect(itens).toContainText("Seu plano não permite mais lojas.");
    await expect(janela).toBeVisible();
    await page.unroute(/\/v1\/lojas$/, recusaASegunda);

    const pergunta = page.getByRole("dialog", { name: "Descartar a lista?" });
    await page.keyboard.press("Escape");
    await pergunta.getByRole("button", { name: "Voltar à lista", exact: true }).click();
    await expect(pergunta).toBeHidden();
    await expect(itens).toHaveCount(1);
    await janela.getByRole("button", { name: "Cancelar", exact: true }).click();
    await pergunta.getByRole("button", { name: "Descartar", exact: true }).click();
    await expect(janela).toBeHidden();
    expect((await lojas()).filter((l) => l.cnpj).map((l) => l.cnpj).sort()).toEqual([NORTE, LESTE].sort());
  });

  test("CNPJ que já é de uma loja: o Enter não cria; só «Adicionar mesmo assim»", async () => {
    const { janela, cnpj, nome } = await novaLoja();
    await cnpj.fill(NORTE);
    await expect(nome).toHaveValue("Loja Norte");
    await expect(janela.getByTestId("nl-repetida")).toContainText("Este CNPJ pertence à loja «Loja Norte»");
    await nome.press("Enter");
    await expect(janela).toBeVisible();
    expect((await lojas()).filter((l) => l.cnpj === NORTE)).toHaveLength(1);
    await janela.getByRole("button", { name: "Adicionar mesmo assim", exact: true }).click();
    await expect(janela).toBeHidden();
    expect((await lojas()).filter((l) => l.cnpj === NORTE)).toHaveLength(2);
  });

  test("cliente novo: outro CNPJ (não achado) ou campo vazio tiram o que a consulta pôs; cidade digitada segura o endereço", async () => {
    await page.goto("/cadastros/clientes/novo?completo=1");
    const documento = page.getByTestId("documento");
    const razao = campo("Razão social");
    await documento.fill(NORTE);
    await expect(razao).toHaveValue("FILIAL NORTE DE TESTE LTDA");
    await documento.fill(FORA);
    await expect(razao).toHaveValue("");
    await expect(page.getByTestId("nome")).toHaveValue("");
    await documento.fill(SUL);
    await expect(razao).toHaveValue("FILIAL SUL DE TESTE LTDA");
    await documento.fill("");
    await expect(razao).toHaveValue("");

    await page.goto("/cadastros/clientes/novo?completo=1");
    const cidade = page.getByRole("combobox", { name: "Cidade", exact: true }).first(); // o campo de cidade sugere municípios
    await abrirParte(page, "Endereços"); // CEL-04: no celular o formulário é por partes
    await cidade.fill("Ilhéus");
    await abrirParte(page, "Dados gerais");
    await documento.fill(NORTE);
    await expect(razao).toHaveValue("FILIAL NORTE DE TESTE LTDA");
    await abrirParte(page, "Endereços");
    await expect(campo("Logradouro").first()).toHaveValue("");
    await expect(cidade).toHaveValue("Ilhéus");
  });

  test("cliente gravado: o aviso diz que os dados foram mantidos", async () => {
    const c = await criar("clientes", { tipo_pessoa: "PJ", nome: "Gravado", razao_social: "Gravado Ltda" });
    await page.goto(`/cadastros/clientes/${c.id}/editar`);
    await page.getByTestId("documento").fill(LESTE);
    await expect(page.getByTestId("cnpj-status")).toContainText("Os dados já preenchidos foram mantidos");
    await expect(campo("Razão social")).toHaveValue("Gravado Ltda");
  });

  test("NF-e: «Usar este cadastro» de fornecedor escolhe o fornecedor", async () => {
    await page.goto("/fiscal/nfe/novo");
    await parteDaNota(page, "Destinatário");
    await campo("CPF ou CNPJ do destinatário").fill(FORNEC);
    await expect(page.getByTestId("documento-duplicado")).toContainText("Já existe fornecedor");
    await page.getByRole("button", { name: "Usar este cadastro", exact: true }).click();
    await expect(page.locator(".fis-dest-resumo")).toContainText("Fornecedor Cadastrado Ltda");
  });

  test("NF-e: cliente escolhido não se mistura com outro CNPJ", async () => {
    await page.goto("/fiscal/nfe/novo");
    await parteDaNota(page, "Destinatário");
    const documento = campo("CPF ou CNPJ do destinatário");
    await documento.fill(OESTE);
    await page.getByRole("button", { name: "Usar este cadastro", exact: true }).click();
    await page.locator(".fis-dest-resumo").getByRole("button", { name: /Editar/ }).click();
    // o mesmo número, apagando e redigitando o último dígito: o cadastro escolhido fica
    await documento.press("End");
    await documento.press("Backspace");
    await documento.press(OESTE.slice(-1));
    await expect(campo("Razão social do destinatário")).toHaveValue("Cliente Cadastrado Ltda");
    await expect(campo("Logradouro")).toHaveValue("Rua do Cadastro");
    await expect(campo("Inscrição municipal")).toHaveValue("998877");
    // outro CNPJ: nada do cliente anterior fica
    await documento.fill(SUL);
    await expect(campo("Razão social do destinatário")).toHaveValue("FILIAL SUL DE TESTE LTDA");
    await expect(campo("Logradouro")).toHaveValue("RUA DA ALFANDEGA");
    await expect(campo("Inscrição estadual")).toHaveValue("");
    await expect(campo("Inscrição municipal")).toHaveValue("");
    await documento.fill(FORA);
    await expect(campo("Razão social do destinatário")).toHaveValue("");
    await expect(campo("Logradouro")).toHaveValue("");
  });

  test("NF-e: trocar ou limpar a transportadora não deixa o endereço da outra", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    await page.goto("/fiscal/nfe/novo");
    await parteDaNota(page, "Transporte");
    await page.getByRole("radio", { name: /Remetente \(CIF\)/ }).click();
    const cnpj = campo("CNPJ da transportadora");
    const rua = campo("Endereço da transportadora");
    const nome = campo("Razão social da transportadora");
    await cnpj.fill(NORTE);
    await expect(rua).toHaveValue(/alfandega/i);
    await cnpj.fill(FORA);
    await expect(rua).toHaveValue("");
    await expect(nome).toHaveValue("");
    await cnpj.fill(SUL);
    await expect(rua).toHaveValue(/alfandega/i);
    await page.getByLabel("Buscar transportadora", { exact: true }).first().click();
    await page.locator('input[aria-label="Buscar transportadora"]').fill("Cadastrada");
    await page.getByRole("option", { name: /Transportes Cadastrada/ }).click();
    await expect(nome).toHaveValue("Transportes Cadastrada");
    await expect(rua).toHaveValue("");
    await expect(campo("Cidade da transportadora")).toHaveValue("");
    await page.getByRole("button", { name: "Limpar transportadora" }).click();
    await expect(nome).toHaveValue("");
    await expect(cnpj).toHaveValue("");
  });

  /** Cliente gravado com endereço e complemento, aberto para editar, já com o que «Buscar dados» trouxe da Receita. */
  const gravadoAtualizado = async (nome: string, documento: string) => {
    const c = await criar("clientes", {
      tipo_pessoa: "PJ", nome, razao_social: `${nome} Ltda`, documento,
      enderecos: [{ principal: true, cep: "44001000", logradouro: "Rua Gravada", numero: "7", complemento: "Sala 2", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }],
    });
    await page.goto(`/cadastros/clientes/${c.id}/editar`);
    await expect(campo("Razão social")).toHaveValue(`${nome} Ltda`);
    await page.getByTestId("buscar-cnpj").click();
    await expect(campo("Razão social")).toHaveValue(receita(documento).razao_social);
    await abrirParte(page, "Endereços");
    await expect(campo("Complemento").first()).toHaveValue("");
    await abrirParte(page, "Dados gerais");
    return c.id as string;
  };

  test("cliente gravado: desfazer «Buscar dados» devolve também o que a consulta apagou", async () => {
    const id = await gravadoAtualizado("Sala Dois", NORTE);
    const documento = page.getByTestId("documento");
    // em tela estreita o botão desce, para o CNPJ caber inteiro no campo
    if (page.viewportSize()!.width <= 380) {
      const i = (await documento.boundingBox())!;
      expect((await page.getByTestId("buscar-cnpj").boundingBox())!.y).toBeGreaterThanOrEqual(i.y + i.height);
    }
    await documento.fill("");
    await expect(campo("Razão social")).toHaveValue("Sala Dois Ltda");
    await abrirParte(page, "Endereços");
    await expect(campo("Logradouro").first()).toHaveValue("Rua Gravada");
    await expect(campo("Complemento").first()).toHaveValue("Sala 2");
    await abrirParte(page, "Dados gerais");
    await documento.fill(NORTE);
    const salvo = page.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes("/v1/clientes/" + id));
    await page.getByRole("button", { name: /^Salvar/ }).first().click();
    expect((await salvo).ok()).toBeTruthy();
    const depois = await (await page.request.get("/v1/clientes/" + id, { headers: h })).json();
    expect(depois.enderecos[0].complemento).toBe("Sala 2");
  });

  test("cliente gravado: CEP que não se acha depois de «Buscar dados» devolve o endereço gravado", async () => {
    await gravadoAtualizado("Sem Rua", SUL);
    await abrirParte(page, "Endereços");
    const cep = campo("CEP").first();
    const rua = campo("Logradouro").first();
    const naoAchado = () => page.waitForResponse((r) => r.url().includes("/consultas/cep/" + CEP_SEM_RESPOSTA));
    let resposta = naoAchado();
    await cep.fill(CEP_SEM_RESPOSTA);
    await resposta;
    await expect(rua).toHaveValue("Rua Gravada");
    await expect(campo("Complemento").first()).toHaveValue("Sala 2");
    await expect(cep).toHaveValue("69999-999");
    // um CEP que se acha ainda troca o endereço; outro que não se acha volta ao gravado
    await cep.fill("44002000");
    await expect(rua).toHaveValue("Avenida do CEP");
    resposta = naoAchado();
    await cep.fill(CEP_SEM_RESPOSTA);
    await resposta;
    await expect(rua).toHaveValue("Rua Gravada");
  });

  test("Nova loja: CEP que nunca responde não segura o «Adicionar loja»", async () => {
    const { janela, nome } = await novaLoja();
    await janela.getByTestId("nl-sem-cnpj").click();
    await nome.fill("Depósito Mudo");
    await janela.getByTestId("cfg-nova-cep").fill(CEP_MUDO);
    await janela.getByTestId("cfg-nova-salvar").click();
    await expect(janela).toBeHidden({ timeout: 20_000 });
    expect((await lojas()).find((l) => l.nome === "Depósito Mudo")!.cep).toBe(CEP_MUDO);
  });

  test("Configurar › Lojas: com o cartão do CNPJ aberto, «Adicionar loja» continua à vista", async () => {
    await page.goto("/configurar?passo=lojas");
    await page.getByTestId("cfg-add-loja").click();
    await page.getByTestId("cfg-nova-cnpj").fill(SUL);
    await expect(page.getByTestId("cfg-nova-auto-2")).toBeVisible();
    const salvar = page.getByTestId("cfg-nova-salvar");
    await expect(salvar).toBeInViewport({ ratio: 1 });
    // e não por baixo do «Continuar» preso no rodapé
    const botao = (await salvar.boundingBox())!;
    expect(botao.y + botao.height).toBeLessThanOrEqual((await page.getByTestId("cfg-continuar").boundingBox())!.y);
  });

  test("Configurar › Empresa: apagar ou trocar o CNPJ gravado e voltar a ele não troca o que está salvo", async () => {
    const loja = ((await (await page.request.get("/v1/lojas/gestao", { headers: h })).json()) as { id: string; nome: string }[])[0].id;
    const atual = await (await page.request.get(`/v1/lojas/${loja}/empresa`, { headers: h })).json();
    const put = await page.request.put(`/v1/lojas/${loja}/empresa`, {
      headers: h,
      data: { ...atual, cnpj: NORTE, razao_social: "Empresa Gravada Ltda", fantasia: "Gravada", cep: "44001000", logradouro: "Rua Gravada", numero: "7", complemento: "Sala 2", bairro: "Centro", cidade: "Feira de Santana", uf: "BA", codigo_municipio: "2910800" },
    });
    expect(put.ok(), await put.text()).toBeTruthy();
    await page.goto("/configurar?passo=cnpj");
    const cnpj = page.getByTestId("cfg-cnpj");
    const razao = page.getByTestId("cfg-auto-0");
    const endereco = page.getByTestId("cfg-auto-2");
    await expect(razao).toHaveText("Empresa Gravada Ltda");
    await cnpj.fill("");
    await cnpj.fill(NORTE);
    await expect(razao).toHaveText("Empresa Gravada Ltda");
    await expect(endereco).toContainText("Rua Gravada, 7");
    await cnpj.fill(SUL);
    await expect(razao).toHaveText("FILIAL SUL DE TESTE LTDA");
    await cnpj.fill(NORTE);
    await expect(razao).toHaveText("Empresa Gravada Ltda");
    await expect(endereco).toContainText("Rua Gravada, 7");
    const salvo = page.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes(`/lojas/${loja}/empresa`));
    await page.getByTestId("cfg-continuar").click();
    expect((await salvo).ok()).toBeTruthy();
    const depois = await (await page.request.get(`/v1/lojas/${loja}/empresa`, { headers: h })).json();
    expect([depois.razao_social, depois.logradouro, depois.complemento, depois.codigo_municipio]).toEqual(["Empresa Gravada Ltda", "Rua Gravada", "Sala 2", "2910800"]);
  });

  /** Rascunho de NF-e gravado pela API, aberto para editar. */
  const rascunhoDaNota = async (corpo: Record<string, unknown>) => {
    const ler = async (rota: string) => (await (await page.request.get("/v1/" + rota, { headers: h })).json()) as { items: { id: string; nome: string }[] };
    const cfg = await page.request.put("/v1/fiscal/config", { headers: h, data: configFiscal("CNPJ Desfaz Ltda", "CNPJ Desfaz") });
    expect(cfg.ok(), await cfg.text()).toBeTruthy();
    const natureza = (await ler("fiscal/naturezas?per_page=100")).items.find((n) => n.nome === "Venda de mercadoria")!.id;
    const loja = (await ler("lojas")) as unknown as { id: string }[];
    const produto = await criar("produtos", { nome: "Produto do Rascunho", custo: "5,00", lojas: [{ loja_id: loja[0].id }] });
    const nota = await criar("fiscal/nfe", { natureza_id: natureza, itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "10,00" }], ...corpo });
    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
  };

  test("LOJA-75: rascunho reaberto guarda o que foi digitado e não deixa o endereço da transportadora anterior", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    const transportadora = ((await (await page.request.get("/v1/transportadoras", { headers: h })).json()) as { items: { id: string }[] }).items[0].id;
    await rascunhoDaNota({
      destinatario: destinatarioFiscal("Nome Gravado no Rascunho", NORTE, enderecoDestinatario),
      transporte: { modalidade: 0, transportadora_id: transportadora, documento: OESTE, nome: "Transportes Cadastrada", endereco: "Rua da Antiga, 1", cidade: "Salvador", uf: "BA", volume: {} },
    });
    await parteDaNota(page, "Destinatário");
    await expect(campo("Razão social do destinatário")).toHaveValue("Nome Gravado no Rascunho");
    // destinatário digitado à mão: corrigir ou apagar o número não apaga nada do que a pessoa escreveu
    for (const documento of [SUL, ""]) {
      await campo("CPF ou CNPJ do destinatário").fill(documento);
      await expect(campo("Razão social do destinatário")).toHaveValue("Nome Gravado no Rascunho");
      await expect(campo("Inscrição estadual")).toHaveValue("111222333");
      await expect(campo("Logradouro")).toHaveValue(enderecoDestinatario.logradouro);
    }
    await campo("CPF ou CNPJ do destinatário").fill(SUL);
    await expect(page.getByTestId("cnpj-status").first()).toContainText("Os dados já preenchidos foram mantidos");
    await expect(campo("Razão social do destinatário")).toHaveValue("Nome Gravado no Rascunho");

    await parteDaNota(page, "Transporte");
    await expect(campo("Endereço da transportadora")).toHaveValue("Rua da Antiga, 1");
    await page.getByRole("button", { name: "Limpar transportadora" }).click();
    await expect(campo("Endereço da transportadora")).toHaveValue("");
    await expect(campo("Cidade da transportadora")).toHaveValue("");
  });

  test("LOJA-75: transportadora do cadastro sem CNPJ mantém o nome e o endereço quando um CNPJ é digitado", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    const semDocumento = await criar("transportadoras", { tipo_pessoa: "PJ", nome: "Transportes Sem Documento", razao_social: "Transportes Sem Documento Ltda", documento: "" });
    await rascunhoDaNota({
      destinatario: destinatarioFiscal("Destinatário do Rascunho", NORTE, enderecoDestinatario),
      transporte: { modalidade: 0, transportadora_id: semDocumento.id, nome: "Transportes Sem Documento", endereco: "Rua Própria, 5", cidade: "Feira de Santana", uf: "BA", volume: {} },
    });
    await parteDaNota(page, "Transporte");
    await expect(campo("Endereço da transportadora")).toHaveValue("Rua Própria, 5");
    const consultou = page.waitForResponse((r) => r.url().includes(`/consultas/cnpj/${SUL}`));
    await campo("CNPJ da transportadora").fill(SUL);
    await consultou;
    // no celular a linha da outra parte da nota fica escondida no documento
    await expect(page.getByTestId("cnpj-status").filter({ visible: true }).first()).toBeVisible();
    await expect(campo("Razão social da transportadora")).toHaveValue("Transportes Sem Documento");
    await expect(campo("Endereço da transportadora")).toHaveValue("Rua Própria, 5");
    await expect(campo("Cidade da transportadora")).toHaveValue("Feira de Santana");
  });

  test("LOJA-75: nome digitado e mantido é avisado quando o CNPJ é de outra razão social", async () => {
    await page.goto("/fiscal/nfe/novo");
    await parteDaNota(page, "Destinatário");
    await campo("Razão social do destinatário").fill("Nome Digitado");
    await campo("CPF ou CNPJ do destinatário").fill(LESTE);
    await expect(page.getByTestId("cnpj-status").first()).toContainText("Os dados já preenchidos foram mantidos");
    await expect(campo("Razão social do destinatário")).toHaveValue("Nome Digitado");
  });

  test("LOJA-75: remover o 1º endereço não faz o desfazer devolver o endereço removido ao seguinte", async () => {
    const c = await criar("clientes", {
      tipo_pessoa: "PJ", nome: "Dois Endereços", razao_social: "Dois Endereços Ltda", documento: "",
      enderecos: [
        { principal: true, cep: "44001000", logradouro: "Rua Gravada", numero: "7", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" },
        { cep: "40020000", logradouro: "Rua do Segundo", numero: "9", bairro: "COMERCIO", cidade: "Salvador", uf: "BA" },
      ],
    });
    await page.goto(`/cadastros/clientes/${c.id}/editar`);
    await page.getByTestId("documento").fill(NORTE);
    await page.getByTestId("buscar-cnpj").click();
    await expect(campo("Razão social")).toHaveValue(receita(NORTE).razao_social);
    await abrirParte(page, "Endereços");
    await expect(campo("Logradouro").first()).toHaveValue(/alfandega/i);
    await page.getByRole("button", { name: "Remover endereço" }).first().click();
    await expect(campo("Logradouro")).toHaveValue("Rua do Segundo");
    await abrirParte(page, "Dados gerais");
    await page.getByTestId("documento").fill("");
    await abrirParte(page, "Endereços");
    await expect(campo("CEP")).toHaveValue("40020-000");
    await expect(page.getByRole("combobox", { name: "Cidade", exact: true })).toHaveValue("Salvador");
  });

  test("LOJA-75: «Cancelar» na «Nova loja» enquanto o salvar espera o CEP não cria a loja", async () => {
    const { janela, nome } = await novaLoja();
    await janela.getByTestId("nl-sem-cnpj").click();
    await nome.fill("Depósito Cancelado");
    cepLento = true;
    await janela.getByTestId("cfg-nova-cep").fill("44003000");
    await janela.getByTestId("cfg-nova-cep").press("Enter");
    await expect.poll(() => presas.length).toBe(2);
    await janela.getByRole("button", { name: "Cancelar", exact: true }).click();
    await expect(janela).toBeHidden();
    let envios = 0;
    const conta = (r: { method(): string; url(): string }) => void (r.method() === "POST" && new URL(r.url()).pathname === "/v1/lojas" && envios++);
    page.on("request", conta);
    const respondeu = page.waitForResponse((r) => r.url().includes("/consultas/cep/44003000"));
    cepLento = false;
    presas.splice(0).forEach((solta) => solta());
    await respondeu;
    // o envio, se houvesse, sairia logo depois da resposta: uma ida e volta à página o deixa passar
    await page.evaluate(() => new Promise((ok) => setTimeout(ok, 500)));
    page.off("request", conta);
    await expect(page.getByText("O cadastro foi interrompido e a loja não foi criada.").first()).toBeVisible();
    expect(envios).toBe(0);
    expect((await lojas()).some((l) => l.nome === "Depósito Cancelado")).toBe(false);
  });

  test("LOJA-75: dados fiscais da loja dizem qual campo apagar para trocar", async () => {
    await page.goto("/fiscal/auxiliares?aba=configuracoes&etapas=1");
    await campo("Razão social").fill("Razão Mantida Ltda");
    await campo("CNPJ").fill(LESTE);
    await expect(page.getByTestId("cnpj-status")).toContainText("limpe os campos que serão substituídos, como «Razão social»");
  });
});
