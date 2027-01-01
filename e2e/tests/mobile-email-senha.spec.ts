import { expect, test, type Locator, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { apiLogada, cadastrarEmpresa, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { caixaBusca, campoBusca } from "./helpers/campos";
import { cnpjUnico, configFiscal, configNfse } from "./helpers/nfse";
import { TEMPO } from "./helpers/tempos";
import { conferirAlturaDeToque, emTodasAsLarguras, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { ehCelular, abrirTrocaDeSenha } from "./helpers/navegacao";
import { moduloSentry, simularSentry } from "./helpers/sentry";
import { aVista, opcoesAVista } from "./helpers/listas";
import { botaoMaisDaLista, itemDoMais } from "./helpers/cadastro";

// EMAIL-63 · campo de e-mail (domínios depois do @, aviso de erro de digitação) e olho da senha, no login e no cadastro.
// Roda no computador e nos cinco perfis de toque, nos temas claro e escuro.

const ENTRADAS = ["/login", "/cadastro"] as const;
const lista = (page: Page) => page.getByRole("listbox", { name: "Domínios sugeridos" });

/** Conta as tentativas de envio: o Enter num campo «clica» no botão do formulário, mesmo que a validação barre depois. */
async function contarEnvios(page: Page) {
  await page.locator("form.auth-form button.primary").evaluate((b) => {
    const w = window as unknown as { envios: number };
    w.envios = 0;
    b.addEventListener("click", () => w.envios++);
  });
  return () => page.evaluate(() => (window as unknown as { envios: number }).envios);
}

/** A tela de entrada com a lista ou o aviso abertos: sem rolagem lateral e, no toque, alvos de 44 px nos dois temas. */
async function conferirEntrada(page: Page, toque: boolean, rotulo: string) {
  await emTodasAsLarguras(page, async ({ tema }) => {
    await semRolagemLateral(page, { repetir: true, mensagem: `${rotulo} ${tema}` });
    if (toque) await verificaLayout(page, { formularios: true, navegacao: ".auth .btn, .senha-olho, .email-dica button, .lista-sugestoes button", conteudo: ".auth-card" });
  }, { larguras: [page.viewportSize()!.width], redimensionar: false });
}

for (const rota of ENTRADAS) {
  test(`${rota}: domínios depois do @ por toque, clique e teclado`, async ({ page }, info) => {
    const { toque } = perfil(info);
    await page.goto(rota);
    const email = page.getByLabel("E-mail", { exact: true });
    await email.click();
    await email.pressSequentially("maria@");
    await expect(lista(page).getByRole("option")).toHaveCount(9);
    await expect(lista(page).getByRole("option").first()).toHaveText("@gmail.com");

    await email.pressSequentially("ho");
    const opcao = lista(page).getByRole("option");
    await expect(opcao).toHaveText(["@hotmail.com"]);
    if (toque) conferirAlturaDeToque((await opcao.boundingBox())!.height, "opção da lista");
    await conferirEntrada(page, toque, `${rota} com a lista`);
    if (toque) await opcao.tap(); else await opcao.click();
    await expect(email).toHaveValue("maria@hotmail.com");
    await expect(lista(page)).toBeHidden();
    await expect(email, "escolher não tira o foco do campo").toBeFocused();

    const envios = await contarEnvios(page);
    // o Tab nunca aceita, nem com uma opção destacada pelas setas
    await email.fill("maria@g");
    await expect(lista(page)).toBeVisible();
    await expect(lista(page).locator('[aria-selected="true"]'), "nada vem destacado").toHaveCount(0);
    await email.press("ArrowDown");
    await email.press("Tab");
    await expect(email).toHaveValue("maria@g");
    await expect(email).not.toBeFocused();

    // setas e Enter escolhem, sem enviar o formulário
    await email.fill("maria@");
    await expect(lista(page)).toBeVisible();
    await email.press("ArrowDown");
    await email.press("ArrowDown");
    await expect(lista(page).getByRole("option").nth(1)).toHaveAttribute("aria-selected", "true");
    await email.press("Enter");
    await expect(email).toHaveValue("maria@hotmail.com");
    await expect(lista(page)).toBeHidden();
    expect(await envios(), "escolher pelo Enter não envia").toBe(0);

    // sem destaque, o Enter (o «próximo» do teclado do celular) não aceita nada e envia como sempre
    await email.fill("maria@g");
    await expect(lista(page)).toBeVisible();
    await email.press("Enter");
    await expect.poll(envios).toBe(1);
    await expect(email).toHaveValue("maria@g");

    // Escape fecha a lista e o que foi digitado fica
    await email.fill("maria@");
    await expect(lista(page)).toBeVisible();
    await email.press("Escape");
    await expect(lista(page)).toBeHidden();
    await expect(email).toHaveValue("maria@");
  });

  test(`${rota}: domínio digitado errado é apontado, e só muda se a pessoa pedir`, async ({ page }, info) => {
    const { toque } = perfil(info);
    await page.goto(rota);
    const email = page.getByLabel("E-mail", { exact: true });
    const dica = page.getByTestId("email-dica");

    await email.fill("maria@gmial.com");
    await expect(dica).toContainText("Domínio sugerido: gmail.com");
    await email.press("Tab");
    await expect(email, "sair do campo não troca nada").toHaveValue("maria@gmial.com");
    await conferirEntrada(page, toque, `${rota} com o aviso`);
    await dica.getByRole("button", { name: "Usar gmail.com" }).click();
    await expect(email).toHaveValue("maria@gmail.com");
    await expect(dica).toBeHidden();

    // pelo teclado o botão some junto com o aviso: o foco volta para o campo
    await email.fill("maria@gmial.com");
    await dica.getByRole("button", { name: "Usar gmail.com" }).press("Enter");
    await expect(email).toHaveValue("maria@gmail.com");
    await expect(email).toBeFocused();

    // um domínio que ainda está sendo digitado não é trocado pelo Tab
    await email.fill("maria@gmail.co");
    await expect(lista(page)).toBeVisible();
    await email.press("Tab");
    await expect(email).toHaveValue("maria@gmail.co");

    await email.fill("maria@loja.nitrous.test");
    await expect(dica).toBeHidden();
    await expect(lista(page)).toBeHidden();
  });

  test(`${rota}: o olho mostra e oculta a senha sem tirar o foco nem o cursor`, async ({ page }, info) => {
    const { toque } = perfil(info);
    await page.goto(rota);
    // o nome «Senha» continua apontando só para o campo, mesmo com o botão junto
    await expect(page.getByLabel("Senha")).toHaveCount(1);
    const senha = page.getByLabel("Senha", { exact: true });
    const olho = page.locator(".senha-olho");
    await expect(senha).toHaveAttribute("type", "password");
    await expect(senha).toHaveAttribute("autocomplete", rota === "/login" ? "current-password" : "new-password");
    await senha.fill("segredo-de-teste-1");
    await senha.evaluate((el: HTMLInputElement) => el.setSelectionRange(3, 3));

    const mostrar = page.getByRole("button", { name: "Mostrar senha" });
    if (toque) await mostrar.tap(); else await mostrar.click();
    await expect(senha).toHaveAttribute("type", "text");
    await expect(senha).toHaveValue("segredo-de-teste-1");
    await expect(senha).toBeFocused();
    await expect(senha).toHaveAttribute("autocapitalize", "none");
    await expect(senha).toHaveAttribute("spellcheck", "false");
    expect(await senha.evaluate((el: HTMLInputElement) => el.selectionStart), "o cursor fica onde estava").toBe(3);
    await dentroDoCampo(senha, olho, toque);
    await conferirEntrada(page, toque, `${rota} com a senha visível`);

    const ocultar = page.getByRole("button", { name: "Ocultar senha" });
    await expect(ocultar, "o nome diz a ação; sem estado de «apertado» junto").not.toHaveAttribute("aria-pressed");
    await ocultar.click();
    await expect(senha).toHaveAttribute("type", "password");
    await expect(senha).toHaveValue("segredo-de-teste-1");
  });
}

/** O botão fica dentro do campo, à direita, e o texto não passa por baixo dele. */
async function dentroDoCampo(campo: Locator, botao: Locator, toque: boolean) {
  const [c, b] = [(await campo.boundingBox())!, (await botao.boundingBox())!];
  expect(Math.abs(b.x + b.width - (c.x + c.width)), "encostado à direita").toBeLessThan(2);
  expect(b.y, "não sai por cima").toBeGreaterThanOrEqual(c.y - 1);
  expect(b.y + b.height, "não sai por baixo").toBeLessThanOrEqual(c.y + c.height + 1);
  expect(await campo.evaluate((el) => parseFloat(getComputedStyle(el).paddingRight)), "recuo do texto").toBeGreaterThanOrEqual(b.width - 1);
  if (toque) {
    conferirAlturaDeToque(b.height, "altura do olho");
    conferirAlturaDeToque(b.width, "largura do olho");
  }
}

test("no login, enviar volta a esconder a senha e o Enter continua entrando", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "olho", empresa: "Loja do Olho", nome: "Dona do Olho" }, info);
  await page.context().clearCookies();
  await page.goto("/login");
  await page.getByLabel("E-mail").fill(email);
  const senha = page.getByLabel("Senha");
  await senha.fill("senha-errada-de-teste");
  await page.getByRole("button", { name: "Mostrar senha" }).click();
  await senha.press("Enter");
  await expect(page.getByRole("alert")).toBeVisible();
  await expect(senha).toHaveAttribute("type", "password");
  await senha.fill(SENHA);
  await senha.press("Enter");
  await expect(page).not.toHaveURL(/login/);
});

test("dentro do ERP: domínio da empresa primeiro, lista à vista no meio e no fim do formulário, e o botão do rodapé esconde a senha", async ({ page, request }, info) => {
  const { toque } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  const { email: dono } = await empresaPorApi(request, { prefixo: "dominio", empresa: "Loja do Domínio", nome: "Dona do Domínio" }, info);
  await entrar(page, dono, { aguardarSaida: true });
  await page.goto("/cadastros/clientes/novo?completo=1");
  const email = page.getByLabel("E-mail", { exact: true }).first();
  const escolher = async () => {
    const primeira = lista(page).getByRole("option").first();
    await lista(page).evaluate((el) => { el.scrollTop = 0; });
    if (toque) await primeira.tap(); else await primeira.click();
    await expect(email).toHaveValue("cliente@nitrous.test");
    await expect(lista(page)).toBeHidden();
  };

  // no meio do formulário, com o campo perto do pé da janela (onde a barra de salvar fica)
  await email.evaluate((el) => el.scrollIntoView({ block: "end" }));
  await email.fill("cliente@");
  await expect(lista(page).getByRole("option").first()).toHaveText("@nitrous.test");
  await opcoesAVista(lista(page), "campo no meio");
  expect(await aVista(email), "o campo segue à vista").toBe(true);
  await semRolagemLateral(page, { repetir: true });
  await escolher();

  // o teclado do celular encolhe a área visível com a lista aberta
  if (toque) {
    const janela = page.viewportSize()!;
    await email.fill("cliente@");
    await page.setViewportSize({ width: janela.width, height: 460 });
    await opcoesAVista(lista(page), "com o teclado aberto");
    await page.setViewportSize(janela);
    await escolher();
  }

  // campo como o último do formulário: some o que vem depois dele, menos a barra de salvar
  await email.evaluate((el) => {
    for (let n: Element = el.closest(".f")!; n.parentElement && !n.matches(".page, main"); n = n.parentElement) {
      for (let s = n.nextElementSibling; s; s = s.nextElementSibling) {
        if (!s.matches(".savebar") && !s.querySelector(".savebar")) (s as HTMLElement).style.display = "none";
      }
    }
  });
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  await email.fill("cliente@");
  await opcoesAVista(lista(page), "último campo");
  // aberta para cima, a lista continua encostada no campo quando as opções encolhem
  await expect(lista(page)).toHaveAttribute("data-lado", "acima");
  const folga = await lista(page).evaluate((el) => {
    const opcoes = [...el.querySelectorAll<HTMLElement>('[role="option"]')];
    for (const o of opcoes.slice(1)) o.style.display = "none";
    const campo = document.activeElement!.getBoundingClientRect();
    const r = el.getBoundingClientRect();
    for (const o of opcoes) o.style.display = "";
    return campo.top - r.bottom;
  });
  expect(Math.abs(folga), "distância entre a lista e o campo").toBeLessThan(10);
  await escolher();

  // o botão do rodapé não envia um formulário, e mesmo assim a senha volta a ficar escondida
  await page.goto("/");
  await abrirTrocaDeSenha(page, toque);
  const janela = page.getByRole("dialog", { name: "Alterar senha" });
  const atual = janela.getByTestId("senha-atual");
  await atual.fill(SENHA);
  await janela.getByRole("button", { name: "Mostrar senha" }).first().click();
  await expect(atual).toHaveAttribute("type", "text");
  await janela.getByTestId("senha-salvar").click();
  await expect(atual).toHaveAttribute("type", "password");
});

test("numa janela, o primeiro Esc fecha só a lista de domínios e o segundo fecha a janela", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("email.esc", info);
  await cadastrarEmpresa(page, "Loja do Esc", email, { nome: "Dona do Esc", titulo: "Dona" });
  const { put, post } = await apiLogada(page.request, email);
  await put("/fiscal/config", configFiscal("Loja do Esc Ltda", "Loja do Esc", cnpjUnico()));
  await put("/fiscal/nfse/config", configNfse());
  const nota = await post("/fiscal/nfse", { descricao: "Consultoria em sistemas", codigo_tributacao: "010101", valor_servicos: "800.00", aliquota_iss: "2.00", tomador: { documento: "11444777000161", nome: "Comercial Serra Ltda" } });
  await post(`/fiscal/nfse/${nota.id}/emitir`, {});
  await page.goto(`/fiscal/nfse/${nota.id}`);
  // CEL-15A: no celular a janela é uma folha, e fechar com o endereço digitado pergunta antes de descartar
  const { celular } = perfil(info);
  const abrir = async () => {
    if (celular) {
      // CEL-15B: na NFS-e do celular o envio fica na folha «Mais ações»
      await page.getByRole("button", { name: "Mais ações" }).click();
      await page.getByRole("button", { name: "Enviar por e-mail" }).click();
      return;
    }
    await page.getByRole("button", { name: /Compartilhar/ }).click();
    await page.getByTestId("enviar-email").click();
  };
  const campo = page.getByTestId("email-para");
  const pergunta = page.getByRole("dialog").filter({ hasText: "Sair sem salvar?" }).last();
  const confirmarSaida = async () => {
    if (!celular) return;
    await expect(pergunta).toBeVisible();
    await pergunta.getByRole("button", { name: "Sair sem salvar", exact: true }).click();
  };

  await abrir();
  await campo.fill("tomador@");
  await opcoesAVista(lista(page), "numa janela");
  // a lista não some no mesmo instante em que o campo perde o foco: o clique logo abaixo dela ainda chega
  const aindaAberta = await campo.evaluate(async (el: HTMLInputElement) => {
    el.blur();
    await new Promise((r) => setTimeout(r, 40));
    return !!document.querySelector(".email-ancora [role=listbox]");
  });
  expect(aindaAberta, "a lista espera o clique").toBe(true);
  await expect(lista(page)).toBeHidden();
  await campo.fill("tomador@");
  await expect(lista(page)).toBeVisible();
  await campo.press("Escape");
  await expect(lista(page)).toBeHidden();
  await expect(campo, "a janela continua aberta").toHaveValue("tomador@");
  await expect(pergunta, "o primeiro Esc não chega à janela").toHaveCount(0);
  await campo.press("Escape");
  await confirmarSaida();
  await expect(campo).toBeHidden();

  // endereço completo: não há lista, e o primeiro Esc já fecha a janela
  await abrir();
  await campo.fill("tomador@nitrous.test");
  await expect(lista(page)).toBeHidden();
  await campo.press("Escape");
  await confirmarSaida();
  await expect(campo).toBeHidden();
});

test("a busca numa janela mostra as opções inteiras, e o primeiro Esc fecha só a busca", async ({ page, request }, info) => {
  const { toque } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  const c = await empresaPorApi(request, { prefixo: "buscaesc", empresa: "Loja da Busca", nome: "Dona da Busca" }, info);
  const [loja] = await c.get("/lojas");
  const [unidade] = await c.get("/unidades");
  const produto = await c.post("/produtos", { nome: "Furadeira de Bancada", unidade_id: unidade.id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: loja.id, minimo: "0", maximo: "100", atual: "0" }] });
  for (const n of ["Um", "Dois", "Três"]) await c.post("/clientes", { tipo_pessoa: "PF", nome: `Maria ${n}` });
  await entrar(page, c.email, { aguardarSaida: true });
  await page.goto(`/itens/produtos/${produto.id}`);
  // CEL-09A: na ficha do celular a espera fica em «Mais ações»
  if (await ehCelular(page)) {
    await botaoMaisDaLista(page).click();
    await itemDoMais(page, "Avisar na chegada do produto").click();
  } else await page.getByTestId("ficha-espera").click();
  const janela = page.getByRole("dialog", { name: "Avisar na chegada do produto" });
  const busca = caixaBusca(page, toque, "Cliente", janela);
  const abrirBusca = async () => {
    if (toque) await campoBusca(page, toque, "Cliente", janela).click();
    await busca.fill("Maria");
  };

  await abrirBusca();
  // no toque a busca é uma folha própria; no computador, a lista sob o campo
  const opcoes = (toque ? page.getByRole("dialog", { name: "Cliente", exact: true }) : janela).getByRole("listbox");
  await expect(opcoes.getByRole("option")).toHaveCount(3);
  if (!toque) await opcoesAVista(opcoes, "busca numa janela");
  await busca.press("Escape");
  await expect(opcoes).toBeHidden();
  await expect(janela).toBeVisible();
  if (!toque) {
    // lista fechada: o Enter não escolhe o que ninguém vê
    await busca.press("Enter");
    await expect(janela.getByTestId("espera-cliente")).toHaveCount(0);
    // a seta e o clique reabrem a lista que o Esc fechou
    await busca.press("ArrowDown");
    await expect(opcoes).toBeVisible();
    await busca.press("Escape");
    await expect(opcoes).toBeHidden();
    await busca.click();
    await expect(opcoes).toBeVisible();
    await busca.press("Escape");
    await expect(opcoes).toBeHidden();
    await busca.press("Escape");
    await expect(janela).toBeHidden();
  }
});

test("o replay de erro não leva a senha mostrada na tela", async ({ page, baseURL }) => {
  await simularSentry(page, baseURL!, 1);
  const sdk = page.waitForResponse((res) => moduloSentry.test(new URL(res.url()).pathname));
  await page.goto("/login");
  await sdk;
  const replay = page.waitForRequest((req) => new URL(req.url()).pathname === "/api/4/envelope/" && !!req.postData()?.includes('"type":"replay_recording"'));
  const senha = page.getByLabel("Senha");
  await senha.fill("segredo-do-replay-1");
  await page.getByRole("button", { name: "Mostrar senha" }).click();
  await expect(senha).toHaveAttribute("type", "text");
  await senha.pressSequentially("-visivel");
  // Repete até o SDK instalar os listeners globais após o download.
  await page.evaluate(() => {
    let tentativas = 0;
    const timer = setInterval(() => {
      if (++tentativas >= 10) clearInterval(timer);
      throw new TypeError("erro de teste com a senha à vista");
    }, 100);
  });
  expect((await replay).postData()).not.toMatch(/segredo-do-replay|-visivel/);
});
