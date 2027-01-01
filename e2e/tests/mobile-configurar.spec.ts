import { expect, test, type Page } from "@playwright/test";
import { criarContaConfirmada } from "./helpers/confirmacao-email";
import { verificaLayout, verificaLayoutAssistente, aplicarTema, conferirAlturaDeToque } from "./helpers/layout";
import { SENHA, apiLogada, entrar } from "./helpers/empresa";
import { certificadoA1Teste } from "./helpers/certificado";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// ONB-01 a ONB-03: «Configurar o Nitrous». Código do e-mail → Olá → CNPJ → ramo → lojas → marca → dados → recebimento →
// notas → equipe → conectar → proteger → no bolso → tour → tudo pronto, com «Pular», retomada em outro aparelho e «Terminar depois». Roda no computador e em todos os perfis de toque (specs `mobile-*`). A consulta do CNPJ é simulada.
const CNPJ = "42407426000104";
const CONSULTA = {
  cnpj: CNPJ, razao_social: "Papelaria Aurora Comercio Ltda", nome_fantasia: "PAPELARIA AURORA", situacao: "ATIVA", cnae: "4761003", email: "contato@aurora.nitrous.test", telefone: "7133334444",
  endereco: { cep: "40020000", logradouro: "RUA DA ALFANDEGA", numero: "120", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA" },
};

async function criarConta(p: Page, empresa: string, email: string) {
  // cadastro:ok os testes seguem pela configuração («Olá») e não pelo Início: o cadastrarEmpresa pula tudo e confere o Início
  await p.goto("/cadastro");
  await p.getByLabel("Nome da empresa").fill(empresa);
  await p.getByLabel("Seu nome").fill("Marina " + empresa);
  await p.getByLabel("E-mail").fill(email);
  await p.getByLabel("Senha").fill(SENHA);
  await criarContaConfirmada(p);
}

const png = (p: Page) =>
  p.evaluate(() => {
    const c = document.createElement("canvas");
    c.width = 240;
    c.height = 100;
    const x = c.getContext("2d")!;
    x.fillStyle = "#146c50";
    x.fillRect(0, 0, 240, 100);
    return c.toDataURL().split(",")[1];
  });

test("configurar: código → Olá até «Tudo pronto», salvo a cada passo e retomado em outro aparelho", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByTestId>) => (toque ? l.tap() : l.click());
  await p.route("**/v1/consultas/cnpj/*", (r) => r.fulfill({ json: CONSULTA }));
  const email = `marina.${info.project.name}.${Date.now()}@nitrous.test`;
  const rotulo = p.getByTestId("cfg-rotulo");

  // 0 → 1 · o código certo leva direto ao «Olá», sem passar pelo Painel
  await criarConta(p, "Aurora Onb", email);
  await expect(p).toHaveURL(/\/configurar/);
  await expect(p.getByRole("heading", { level: 1, name: /^Olá, Marina\./ })).toBeVisible();
  await expect(p.getByTestId("cfg-pular-tudo")).toBeVisible();
  await expect(rotulo).toContainText("1 de 13");
  for (const tema of ["light", "dark"]) {
    await aplicarTema(p, tema);
    await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  }
  await aplicarTema(p, "light");
  await clicar(p.getByTestId("cfg-continuar"));

  // 2 · CNPJ: a consulta preenche razão social, fantasia, endereço, regime e atividade
  await expect(p.getByRole("heading", { level: 1, name: "CNPJ da empresa" })).toBeVisible();
  await expect(rotulo).toContainText("2 de 13");
  await expect(p.getByTestId("cfg-salvo")).toContainText("Salvo");
  await p.getByTestId("cfg-cnpj").fill(CNPJ);
  await clicar(p.getByTestId("cfg-buscar-cnpj"));
  await expect(p.getByTestId("cfg-auto-0")).toHaveText("Papelaria Aurora Comercio Ltda");
  await expect(p.getByTestId("cfg-auto-1")).toHaveText("Papelaria Aurora");
  await expect(p.getByTestId("cfg-auto-2")).toContainText("Salvador/BA");
  await expect(p.getByTestId("cfg-auto-3")).toContainText("Simples Nacional");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-continuar")); // «Está certo»

  // 3 · ramo: «Atacado» deixa à mão as tabelas de preço; sem ramo, não continua
  await expect(p.getByTestId("cfg-seg-atacado")).toBeVisible();
  await expect(p.getByTestId("cfg-continuar")).toBeDisabled();
  await clicar(p.getByTestId("cfg-seg-atacado"));
  await expect(p.getByTestId("cfg-adj")).toContainText("Tabelas de preço e prazos");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-continuar"));

  // 4 · lojas: a principal veio do CNPJ; adiciona outra
  await expect(p.getByTestId("cfg-loja-principal")).toContainText("Papelaria Aurora");
  await expect(p.getByTestId("cfg-loja-principal")).toContainText("Principal");
  await clicar(p.getByTestId("cfg-add-loja"));
  await p.getByTestId("cfg-nova-nome").fill("Depósito Centro");
  await clicar(p.getByTestId("cfg-nova-salvar"));
  await expect(p.getByTestId("cfg-loja")).toContainText("Depósito Centro");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-continuar"));

  // 5 · marca: logomarca, tema e densidade com prévia ao vivo
  await expect(p.getByRole("heading", { level: 1, name: "Identidade da empresa" })).toBeVisible();
  await expect(rotulo).toContainText("5 de 13");
  await p.getByTestId("cfg-logo-arquivo").setInputFiles({ name: "marca.png", mimeType: "image/png", buffer: Buffer.from(await png(p), "base64") });
  await expect(p.getByTestId("cfg-logo-img")).toBeVisible();
  await clicar(p.getByRole("button", { name: "Escuro", exact: true }));
  await expect(p.locator("html")).toHaveAttribute("data-theme", "dark");
  await clicar(p.getByRole("button", { name: "Compacta", exact: true }));
  await expect(p.locator("html")).toHaveAttribute("data-density", "compact");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByRole("button", { name: "Claro", exact: true }));
  await clicar(p.getByTestId("cfg-continuar"));

  const conferir = () => verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  const nosDoisTemas = async () => {
    for (const tema of ["dark", "light"]) {
      await aplicarTema(p, tema);
      await conferir();
    }
  };

  // 6 · dados: escolher de onde vêm; os dados de exemplo entram e saem
  await expect(p.getByRole("heading", { level: 1, name: "Importar seus dados" })).toBeVisible();
  await expect(rotulo).toContainText("6 de 13");
  await expect(p.getByTestId("cfg-continuar")).toBeDisabled();
  await clicar(p.getByTestId("cfg-origem-planilhas"));
  await expect(p.getByRole("link", { name: "Importar Clientes" })).toHaveAttribute("href", "/cadastros/clientes/importar");
  await conferir();
  await clicar(p.getByTestId("cfg-origem-zero"));
  await clicar(p.getByTestId("dex-carregar"));
  await expect(p.getByTestId("dados-exemplo")).toHaveAttribute("data-carregado", "sim", { timeout: 30_000 });
  await clicar(p.getByTestId("dex-remover"));
  await clicar(p.getByRole("dialog").getByRole("button", { name: "Remover dados de exemplo" }));
  await expect(p.getByTestId("dados-exemplo")).toHaveAttribute("data-carregado", "nao", { timeout: 30_000 });
  await nosDoisTemas();
  await clicar(p.getByTestId("cfg-continuar"));

  // 7 · recebimento: «Atacado» pré-marca boleto e transferência e diz o que muda antes de gravar
  await expect(p.getByRole("heading", { level: 1, name: "Formas de recebimento" })).toBeVisible();
  const forma = (tipo: string) => p.getByTestId("cfg-formas").locator(`[data-tipo="${tipo}"]`);
  await expect(forma("boleto")).toHaveAttribute("aria-checked", "true");
  await expect(forma("transferencia")).toHaveAttribute("aria-checked", "true");
  await expect(forma("dinheiro")).toHaveAttribute("aria-checked", "false");
  await expect(p.getByTestId("cfg-mudancas")).toContainText("desativa Dinheiro");
  await clicar(forma("dinheiro")); // a pessoa manda: dinheiro fica
  await expect(p.getByTestId("cfg-mudancas")).not.toContainText("Dinheiro");
  await expect(p.getByTestId("cfg-conta-escolha")).toHaveValue(""); // nenhuma conta tem banco: nasce uma nova, o «Caixa» não é mexido
  await p.getByTestId("cfg-conta-banco").fill("077 · Banco Inter");
  await p.getByTestId("cfg-conta-numero").fill("123456-7");
  await nosDoisTemas();
  // desativar formas pede confirmação, com os nomes
  await clicar(p.getByTestId("cfg-continuar"));
  const confirma = p.getByRole("dialog");
  await expect(confirma).toContainText("Cheque");
  await clicar(confirma.getByRole("button", { name: "Cancelar" }));
  await expect(p.getByRole("heading", { level: 1, name: "Formas de recebimento" })).toBeVisible();
  await clicar(p.getByTestId("cfg-continuar"));
  await clicar(confirma.getByRole("button", { name: "Desativar" }));

  // 8 · notas: certificado de outro CNPJ não passa e o teste fica fechado
  await expect(p.getByRole("heading", { level: 1, name: "Emissão de notas fiscais" })).toBeVisible();
  await expect(p.getByTestId("cfg-emitir-teste")).toBeDisabled();
  const a1 = certificadoA1Teste();
  const enviarA1 = async () => {
    await p.getByTestId("cfg-cert-arquivo").setInputFiles({ name: "empresa.pfx", mimeType: "application/x-pkcs12", buffer: a1.buffer });
    await p.getByTestId("cfg-cert-senha").fill(a1.senha);
    await clicar(p.getByTestId("cfg-cert-enviar"));
  };
  await enviarA1();
  await expect(p.getByText("CNPJ não confere")).toBeVisible();
  await expect(p.getByTestId("cfg-emitir-teste")).toBeDisabled();
  await conferir();

  // fechar no passo 8 e entrar de outro aparelho: «Retomar» leva ao passo 8, com o que já foi salvo
  const ctx2 = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const q = await ctx2.newPage();
  await entrar(q, email, { exato: true });
  await expect(q.getByRole("heading", { level: 1, name: /^(Bom dia|Boa tarde|Boa noite), \S/ })).toBeVisible({ timeout: 30_000 });
  await q.goto("/configurar");
  await expect(q.getByRole("heading", { level: 1, name: /^Bem-vindo de volta/ })).toBeVisible();
  await verificaLayoutAssistente(q, toque, { raiz: ".cfg", geral: false });
  await clicar(q.getByTestId("cfg-continuar"));
  await expect(q.getByRole("heading", { level: 1, name: "Emissão de notas fiscais" })).toBeVisible();
  await q.goto("/configurar?passo=receber");
  await expect(q.getByTestId("cfg-conta-banco")).toHaveValue("077 · Banco Inter");
  await expect(q.getByTestId("cfg-conta-escolha").locator("option:checked")).toHaveText("077 · Banco Inter");
  await expect(q.getByTestId("cfg-formas").locator('[data-tipo="dinheiro"]')).toHaveAttribute("aria-checked", "true");
  await expect(q.getByTestId("cfg-formas").locator('[data-tipo="cheque"]')).toHaveAttribute("aria-checked", "false");
  await q.goto("/configurar?passo=segmento");
  await expect(q.getByTestId("cfg-seg-atacado")).toHaveAttribute("aria-pressed", "true");
  await ctx2.close();

  // com a loja no CNPJ do certificado e a configuração fiscal preenchida (pela API), o teste em homologação dá certo
  const login = await p.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const autorizacao = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const fiscal = await p.request.put("/v1/fiscal/config", {
    headers: autorizacao,
    data: {
      razao_social: "Aurora homologação BA", cnpj: "11222333000181", fantasia: "Aurora", ie: "123456789", im: "", cnae: "4761003", crt: 1,
      cep: "40020000", logradouro: "Rua de Teste", numero: "1", complemento: "", bairro: "Centro", cidade: "Salvador", uf: "BA", codigo_municipio: "2927408", telefone: "", email,
      nfe: { ambiente: 2, serie: 1, ultimo: 0, icms_fora_base_piscofins: false, danfe_simplificado: false, info_complementar: "" },
      nfce: { ambiente: 2, serie: 2, ultimo: 0, id_token_homologacao: "000001", id_token_producao: "000002", info_complementar: "" },
      csc_homologacao: "12345678901234567890123456789012", csc_producao: "98765432109876543210987654321098", xml_autorizados: [],
    },
  });
  expect(fiscal.ok(), await fiscal.text()).toBeTruthy();
  await p.goto("/configurar?passo=notas");
  await enviarA1();
  await expect(p.getByTestId("cfg-cert-conferido")).toContainText("Confere");
  // a configuração fiscal completa fica à mão mesmo sem pendência na checagem
  await expect(p.getByTestId("cfg-config-fiscal")).toHaveAttribute("href", /\/fiscal\/auxiliares/);
  await expect(p.getByTestId("cfg-numeracao-ambiente")).toContainText("Produção");
  await p.getByTestId("cfg-proximo-nfe").fill("120"); // continua a numeração do sistema antigo, em Produção
  await clicar(p.getByTestId("cfg-emitir-teste"));
  await expect(p.getByTestId("cfg-deu-certo")).toContainText("protocolo", { timeout: 60_000 });
  await expect(p.getByTestId("cfg-proximo-nfe")).toHaveValue("120"); // a nota de teste (homologação) não usa o número de Produção
  // baixar pede confirmação; campo vazio é «não informado»
  await p.getByTestId("cfg-proximo-nfe").fill("100");
  await clicar(p.getByTestId("cfg-continuar"));
  await expect(p.getByRole("dialog")).toContainText("de 120 para 100");
  await clicar(p.getByRole("dialog").getByRole("button", { name: "Cancelar" }));
  await expect(p.getByRole("heading", { level: 1, name: "Emissão de notas fiscais" })).toBeVisible();
  await p.getByTestId("cfg-proximo-nfe").fill("");
  await p.getByTestId("cfg-serie-nfce").fill("");
  await nosDoisTemas();
  await clicar(p.getByTestId("cfg-continuar"));
  await expect(p.getByRole("heading", { level: 1, name: "Equipe da empresa" })).toBeVisible();
  const gravado = await (await p.request.get("/v1/fiscal/config", { headers: autorizacao })).json();
  expect([gravado.numeracao.nfe_producao, gravado.nfe.serie, gravado.nfce.serie, gravado.nfe.ambiente]).toEqual([119, 1, 2, 2]);

  // 9 · equipe: grupos do ramo, convite por e-mail; pelo WhatsApp só com o canal da empresa ligado
  await expect(p.getByRole("heading", { level: 1, name: "Equipe da empresa" })).toBeVisible();
  const grupo = p.getByTestId("cfg-conv-grupo");
  await expect(grupo.locator('optgroup[label="Sugeridos para o seu ramo"] option')).toHaveCount(4);
  await expect(grupo.locator('optgroup[label="Sugeridos para o seu ramo"]')).toContainText("Vendedor interno");
  await clicar(p.getByTestId("cfg-via-whatsapp"));
  await p.getByTestId("cfg-conv-nome").fill("Bruno Souza");
  await p.getByTestId("cfg-conv-email").fill(`bruno.${info.project.name}.${Date.now()}@nitrous.test`);
  await p.getByTestId("cfg-conv-whatsapp").fill("71999990000");
  await grupo.selectOption({ label: "Vendedor interno (balcão)" });
  await clicar(p.getByTestId("cfg-conv-enviar"));
  await expect(p.getByText("Conecte o WhatsApp da empresa", { exact: false })).toBeVisible();
  await conferir();
  await clicar(p.getByTestId("cfg-via-email"));
  await clicar(p.getByTestId("cfg-conv-enviar"));
  await expect(p.getByTestId("cfg-enviados")).toContainText("Bruno Souza");
  await expect(p.getByTestId("cfg-enviados")).toContainText("Vendedor interno");
  await nosDoisTemas();
  await clicar(p.getByTestId("cfg-continuar"));

  // ONB-03 · 10 a 13: conectar, proteger, no bolso e tour (aqui pulados); o rótulo conta os 13 passos do servidor
  const titulo = (nome: string) => p.getByRole("heading", { level: 1, name: nome });
  await expect(titulo("Conectar seus canais")).toBeVisible();
  await expect(rotulo).toContainText("10 de 13");
  // §10, item 3: fechou aqui e entrou de outro aparelho → «Retomar» leva a este passo
  const meio = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const r = await meio.newPage();
  await entrar(r, email, { exato: true, aguardarSaida: true });
  await r.goto("/configurar");
  await expect(r.getByRole("heading", { level: 1, name: /^Bem-vindo de volta/ })).toBeVisible();
  await expect(r.locator(".cfg-lead")).toContainText("Última etapa: Conectar");
  await (toque ? r.getByTestId("cfg-continuar").tap() : r.getByTestId("cfg-continuar").click());
  await expect(r.getByRole("heading", { level: 1, name: "Conectar seus canais" })).toBeVisible();
  await meio.close();
  await expect(p.getByTestId("cfg-canais").locator("li")).toHaveCount(4);
  await clicar(p.getByTestId("cfg-conectar-email"));
  await expect(p.getByRole("dialog", { name: "E-mail da loja" })).toBeVisible();
  await p.keyboard.press("Escape");
  await expect(p.getByRole("dialog")).toHaveCount(0);
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-pular"));
  await expect(titulo("Proteja sua conta")).toBeVisible();
  await expect(p.getByTestId("cfg-protecao")).toContainText("Código de entrada");
  await clicar(p.getByTestId("cfg-celular"));
  await expect(p.getByRole("dialog")).toBeVisible();
  await p.keyboard.press("Escape");
  await expect(p.getByRole("dialog")).toHaveCount(0);
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-pular"));
  await expect(titulo("O Nitrous no seu bolso")).toBeVisible();
  await clicar(p.getByRole("button", { name: "iPhone", exact: true }));
  await expect(p.getByTestId("cfg-instalar-passos")).toContainText("Adicionar à Tela de Início");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-pular"));
  await expect(titulo("Quatro recursos essenciais")).toBeVisible();
  await expect(p.getByTestId("cfg-continuar")).toHaveText("Próxima");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-pular"));

  // 14 · «Tudo pronto»
  await expect(titulo("Configuração concluída, Marina!")).toBeVisible();
  await expect(p.getByTestId("cfg-sum-depois").locator('[data-passo="conectar"]')).toContainText("Fazer");
  for (const tema of ["light", "dark"]) {
    await aplicarTema(p, tema);
    await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  }
  await aplicarTema(p, "light");

  // o essencial está no lugar: o servidor guardou cada passo
  const passos = ["ola", "cnpj", "segmento", "lojas", "marca", "dados", "receber", "notas", "equipe"];
  await expect(p.getByTestId("cfg-resumo")).toBeVisible();
  for (const id of passos) await expect(p.getByTestId("cfg-resumo").locator(`[data-passo="${id}"]`)).toContainText("Concluído");
  const st = await p.evaluate(async () => {
    const t = await (await fetch("/v1/auth/refresh", { method: "POST", credentials: "include", headers: { "Content-Type": "application/json" }, body: "{}" }) /* como o app (lib/session.ts) */).json();
    return (await fetch("/v1/onboarding", { headers: { Authorization: `Bearer ${t.access_token}` } })).json();
  });
  expect(st.feitos).toBe(passos.length);
  expect(st.segmentos).toEqual(["atacado"]);

  // «Voltar» leva à tela anterior e o que foi feito continua feito
  await p.goto("/configurar?passo=lojas");
  await expect(p.getByTestId("cfg-loja-principal")).toBeVisible();
  if (!toque) await clicar(p.getByTestId("cfg-voltar"));
  else await p.getByRole("button", { name: "Voltar", exact: true }).first().tap();
  await expect(p.getByTestId("cfg-seg-atacado")).toHaveAttribute("aria-pressed", "true");

  // «Agora não» (na retomada) leva ao Início sem perder nada
  await p.goto("/configurar");
  await expect(p.getByRole("heading", { level: 1, name: /^Bem-vindo de volta/ })).toBeVisible();
  await clicar(p.getByTestId("cfg-agora-nao"));
  await expect(p.getByRole("heading", { level: 1, name: /^(Bom dia|Boa tarde|Boa noite), \S/ })).toBeVisible();
  await ctx.close();
});

test("configurar: «Pular» deixa o passo como pulado e «Pular tudo» vai para o Início", async ({ browser }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByTestId>) => (toque ? l.tap() : l.click());
  await criarConta(p, "Pular Onb", `pular.${info.project.name}.${Date.now()}@nitrous.test`);
  await clicar(p.getByTestId("cfg-continuar"));
  await expect(p.getByTestId("cfg-cnpj")).toBeVisible();
  await clicar(p.getByTestId("cfg-pular")); // pula o CNPJ
  await expect(p.getByTestId("cfg-seg-varejo")).toBeVisible();
  await p.goto("/configurar");
  await expect(p.getByRole("heading", { level: 1, name: /^Bem-vindo de volta/ })).toBeVisible();
  await expect(p.getByTestId("cfg-pulados")).toContainText("Sua empresa pelo CNPJ");

  // «Ainda não emito notas» pula o passo das notas, e ele aparece no resumo
  await p.goto("/configurar?passo=notas");
  await clicar(p.getByTestId("cfg-pular-passo"));
  await expect(p.getByRole("heading", { level: 1, name: "Equipe da empresa" })).toBeVisible();
  await p.goto("/configurar");
  await expect(p.getByTestId("cfg-pulados")).toContainText("Notas fiscais");

  // CNPJ inválido ou fora da Receita não trava: a pessoa preenche à mão
  await p.route("**/v1/consultas/cnpj/*", (r) => r.fulfill({ status: 404, json: { title: "Não encontrado", status: 404 } }));
  await p.goto("/configurar?passo=cnpj");
  await p.getByTestId("cfg-cnpj").fill("11222333000181");
  await clicar(p.getByTestId("cfg-buscar-cnpj"));
  await expect(p.getByTestId("cfg-aviso-cnpj")).toContainText("Preencha manualmente");
  await expect(p.getByTestId("cfg-manual")).toBeVisible();

  // «Pular tudo» marca tudo como pulado, dispensa o primeiro acesso antigo e abre o Início
  await p.goto("/configurar?passo=ola");
  await clicar(p.getByTestId("cfg-pular-tudo"));
  await expect(p.getByRole("heading", { level: 1, name: /^(Bom dia|Boa tarde|Boa noite), \S/ })).toBeVisible();
  const me = await p.evaluate(async () => {
    const t = await (await fetch("/v1/auth/refresh", { method: "POST", credentials: "include", headers: { "Content-Type": "application/json" }, body: "{}" }) /* como o app (lib/session.ts) */).json();
    return (await fetch("/v1/auth/me", { headers: { Authorization: `Bearer ${t.access_token}` } })).json();
  });
  expect(me.primeiro_acesso).toBe(false);
  await ctx.close();
});

test("configurar: o que foi digitado e não salvo só sai com confirmação, e o celular tem «Terminar depois» no topo", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByTestId>) => (toque ? l.tap() : l.click());
  const titulo = (nome: string | RegExp) => p.getByRole("heading", { level: 1, name: nome });
  const pergunta = p.getByRole("dialog");
  const responder = (botao: "Continuar editando" | "Sair sem salvar") => clicar(pergunta.getByRole("button", { name: botao }));
  await criarConta(p, "Rascunho Onb", `rascunho.${info.project.name}.${Date.now()}@nitrous.test`);
  await clicar(p.getByTestId("cfg-continuar"));
  await expect(p.getByTestId("cfg-empresa")).toHaveValue("Rascunho Onb");

  // «Pular» com o nome mudado pergunta; «Continuar editando» mantém o que foi digitado
  await p.getByTestId("cfg-empresa").fill("Rascunho Mudado");
  await clicar(p.getByTestId("cfg-pular"));
  await expect(pergunta).toContainText("Sair sem salvar?");
  await responder("Continuar editando");
  await expect(p.getByTestId("cfg-empresa")).toHaveValue("Rascunho Mudado");
  // «Terminar depois» está no topo em qualquer largura (alvo de 44 px no toque) e também pergunta
  if (toque) {
    const caixa = (await p.getByTestId("cfg-depois").boundingBox())!;
    conferirAlturaDeToque(Math.min(caixa.width, caixa.height));
  }
  await clicar(p.getByTestId("cfg-depois"));
  await responder("Continuar editando");
  await expect(titulo("CNPJ da empresa")).toBeVisible();
  await clicar(p.getByTestId("cfg-pular"));
  await responder("Sair sem salvar");
  await expect(p.getByTestId("cfg-seg-varejo")).toBeVisible();

  // «Continuar» com «Outra loja» aberto e preenchido pergunta; vazio, segue direto
  await p.goto("/configurar?passo=lojas");
  await clicar(p.getByTestId("cfg-add-loja"));
  await p.getByTestId("cfg-nova-nome").fill("Filial Centro");
  await clicar(p.getByTestId("cfg-continuar"));
  await responder("Continuar editando");
  await expect(p.getByTestId("cfg-nova-nome")).toHaveValue("Filial Centro");
  await p.getByTestId("cfg-nova-nome").fill("");
  await clicar(p.getByTestId("cfg-continuar"));
  await expect(titulo("Identidade da empresa")).toBeVisible();
  await expect(pergunta).toHaveCount(0);

  // o rótulo mais comprido cabe entre a seta, o X e o «Pular»
  await p.goto("/configurar?passo=tour");
  await expect(p.getByTestId("cfg-rotulo")).toContainText("Equipe e segurança · 13 de 13");
  expect(await p.getByTestId("cfg-rotulo").evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
  // nada digitado: sai sem perguntar
  await clicar(p.getByTestId("cfg-depois"));
  await expect(titulo(/^(Bom dia|Boa tarde|Boa noite), \S/)).toBeVisible();
  await ctx.close();
});

test("configurar: o Início mostra «Continue configurando», com o que falta, e dá para ocultar", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByTestId>) => (toque ? l.tap() : l.click());
  const dona = `voltar.${info.project.name}.${Date.now()}@nitrous.test`;
  await criarConta(p, "Voltar Onb", dona);
  await clicar(p.getByTestId("cfg-continuar")); // «Olá»
  await expect(p.getByTestId("cfg-cnpj")).toBeVisible();
  await clicar(p.getByTestId("cfg-pular")); // o CNPJ fica para depois
  await expect(p.getByTestId("cfg-seg-varejo")).toBeVisible();
  await p.goto("/configurar?passo=retomar");
  await clicar(p.getByTestId("cfg-agora-nao"));

  // um quadro só: o que falta da configuração no topo e o checklist de implantação embaixo
  const quadro = p.getByTestId("pn-implantacao");
  const continuar = p.getByTestId("pn-continuar");
  await expect(quadro).toHaveCount(1);
  await expect(continuar).toContainText("Continue configurando");
  await expect(continuar).toContainText(/Faltam \d+ etapas para concluir a configuração do Nitrous\./);
  await expect(continuar.locator('[data-pendencia="cnpj"]')).toHaveText("Sua empresa pelo CNPJ");
  await expect(continuar.locator('[data-pendencia="notas"]')).toBeVisible();
  await expect(continuar.locator('[data-pendencia="ola"]')).toHaveCount(0);
  await expect(quadro.getByText(/\d+ de 8 passos/)).toBeVisible();
  for (const tema of ["light", "dark"]) {
    await aplicarTema(p, tema);
    await verificaLayout(p, toque ? undefined : { navegacao: ".nao-existe-no-desktop" });
  }
  await aplicarTema(p, "light");

  // o chip leva ao passo; «Continuar», à tela «Retomar»
  await clicar(continuar.locator('[data-pendencia="cnpj"]'));
  await expect(p).toHaveURL(/\/configurar\?passo=cnpj/);
  await expect(p.getByTestId("cfg-cnpj")).toBeVisible();
  await p.goto("/");
  await clicar(p.getByTestId("pn-cc-continuar"));
  await expect(p.getByRole("heading", { level: 1, name: /^Bem-vindo de volta/ })).toBeVisible();

  // onde não há aviso push, «No seu bolso» termina pelo «Já instalei»: o passo sai do quadro
  await p.goto("/configurar?passo=bolso");
  await clicar(p.getByTestId("cfg-instalei"));
  await clicar(p.getByTestId("cfg-continuar"));
  await expect(p.getByTestId("cfg-tour")).toBeVisible();
  await p.goto("/");
  await expect(continuar.locator('[data-pendencia="cnpj"]')).toBeVisible();
  await expect(continuar.locator('[data-pendencia="bolso"]')).toHaveCount(0);

  // quem já usava o sistema (sem convite) não passa a ver o quadro porque a administração marcou passos
  // (grupo sem venda: o perfil vendedor abriria direto no Modo vendedor no celular e no tablet, fora do Início)
  const antigo = `antigo.${info.project.name}.${Date.now()}@nitrous.test`;
  const api = await apiLogada(request, dona, { verificarGet: true });
  const grupo = await api.post("/grupos-acesso", { nome: "Cadastro", permissoes: ["cadastros.clientes.ver"] });
  const lojas = await api.get("/lojas");
  await api.post("/funcionarios", { nome: "Antigo Cadastrista", email: antigo, lojas: [lojas[0].id], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const ctx3 = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const v = await ctx3.newPage();
  await entrar(v, antigo, { exato: true, aguardarSaida: true });
  const lido = v.waitForResponse((res) => res.url().endsWith("/v1/onboarding") && res.ok());
  await v.goto("/");
  expect((await (await lido).json()).acompanha).toBe(false);
  await expect(v.getByRole("heading", { level: 1, name: /^(Bom dia|Boa tarde|Boa noite), \S/ })).toBeVisible();
  await expect(v.locator("section.pn-impl[aria-busy]")).toHaveCount(0); // o quadro terminou de carregar
  await expect(v.getByTestId("pn-continuar")).toHaveCount(0);
  await ctx3.close();

  // «Ocultar» tira o quadro, com «Desfazer»
  await p.goto("/");
  await clicar(p.getByTestId("pn-cc-ocultar"));
  await expect(p.getByTestId("pn-implantacao")).toHaveCount(0);
  await clicar(p.getByRole("button", { name: "Desfazer" }));
  await expect(p.getByTestId("pn-continuar")).toBeVisible();
  await ctx.close();
});

test("configurar: a empresa antiga que abre Configurações › Primeiro acesso cai no primeiro passo com tela por fazer", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const email = `antiga.${info.project.name}.${Date.now()}@nitrous.test`;
  await criarConta(p, "Antiga Onb", email);
  // «já fez o primeiro acesso antigo» e nunca marcou nada na configuração nova
  await (await apiLogada(request, email)).post("/primeiro-acesso/encerrar", { acao: "concluir" });
  await p.goto("/configuracoes");
  // no celular o índice é por grupos: «Primeiro acesso» está em «Empresa»
  if (p.viewportSize()!.width < 768) await p.getByRole("link", { name: /^Empresa/ }).tap();
  const link = p.getByRole("link", { name: /Primeiro acesso/ });
  await (toque ? link.tap() : link.click());
  // os passos 1 a 5 valem como feitos pelo cadastro antigo; abre no 6, o primeiro por fazer
  await expect(p.getByRole("heading", { level: 1, name: "Importar seus dados" })).toBeVisible();
  await ctx.close();
});

test("configurar: certificado vencido é recusado com a data e o teste continua fechado", async ({ browser }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByTestId>) => (toque ? l.tap() : l.click());
  await criarConta(p, "Vencido Onb", `vencido.${info.project.name}.${Date.now()}@nitrous.test`);
  await expect(p).toHaveURL(/\/configurar/);
  await p.goto("/configurar?passo=notas");
  const a1 = certificadoA1Teste({ validade: { de: "20200101120000Z", ate: "20200102120000Z" } });
  await p.getByTestId("cfg-cert-arquivo").setInputFiles({ name: "vencido.pfx", mimeType: "application/x-pkcs12", buffer: a1.buffer });
  await p.getByTestId("cfg-cert-senha").fill(a1.senha);
  await clicar(p.getByTestId("cfg-cert-enviar"));
  await expect(p.getByTestId("cfg-cert-erro")).toHaveText("Este certificado está fora da validade (válido até 02/01/2020).");
  await expect(p.getByTestId("cfg-cert-conferido")).toHaveCount(0);
  await expect(p.getByTestId("cfg-emitir-teste")).toBeDisabled();
  for (const tema of ["dark", "light"]) {
    await aplicarTema(p, tema);
    await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  }
  await ctx.close();
});

test("configurar: sem permissão para o passo, a tela explica e deixa seguir", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const dona = `sem-permissao.${info.project.name}.${Date.now()}@nitrous.test`;
  await criarConta(p, "Permissao Onb", dona);
  await expect(p).toHaveURL(/\/configurar/);
  // administra a empresa, mas não mexe no certificado nem na equipe
  const api = await apiLogada(request, dona, { verificarGet: true });
  const grupo = await api.post("/grupos-acesso", { nome: "Só a empresa", permissoes: ["config.empresa"] });
  const lojas = await api.get("/lojas");
  const gestora = `gestora.${info.project.name}.${Date.now()}@nitrous.test`;
  await api.post("/funcionarios", { nome: "Gestora Sem Nota", email: gestora, lojas: [lojas[0].id], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });

  const ctx2 = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const q = await ctx2.newPage();
  const clicar = (l: ReturnType<typeof q.getByTestId>) => (toque ? l.tap() : l.click());
  await entrar(q, gestora, { exato: true, aguardarSaida: true });
  await q.goto("/configurar?passo=notas");
  await expect(q.getByRole("heading", { level: 1, name: "Emissão de notas fiscais" })).toBeVisible();
  await expect(q.getByTestId("cfg-sem-permissao")).toContainText("O administrador da empresa pode concluir este depois");
  await expect(q.locator(".cfg-lead")).toContainText("o seu usuário não tem permissão para este passo");
  await expect(q.getByTestId("cfg-cert-arquivo")).toHaveCount(0);
  for (const tema of ["dark", "light"]) {
    await aplicarTema(q, tema);
    await verificaLayoutAssistente(q, toque, { raiz: ".cfg", geral: false });
  }
  await clicar(q.getByTestId("cfg-continuar"));
  await expect(q.getByRole("heading", { level: 1, name: "Equipe da empresa" })).toBeVisible();
  await ctx2.close();
  await ctx.close();
});
