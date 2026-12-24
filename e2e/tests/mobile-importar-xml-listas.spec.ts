import { expect, test, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { xmlNota } from "./helpers/nfe-xml";
import { verificaLayout } from "./helpers/layout";
import { CNPJ_LOJA, configFiscal } from "./helpers/nfse";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";

// «Importar de notas fiscais (XML)» no menu «Mais» das listas de Clientes, Fornecedores, Transportadoras e Produtos.
// Cada lista abre o importador com só o interruptor do cadastro dela ligado, e «Voltar para a lista» volta a ela.
// Sem o parâmetro, o importador segue com todos os interruptores ligados. Roda no desktop e nos 5 perfis de toque.
// Dados sintéticos: e-mails e CNPJs de teste (@nitrous.test e CNPJs fictícios), nada de cliente real.

const run = Date.now().toString(36);
let EMAIL = ""; // criado no beforeAll com o perfil: os perfis compartilham o módulo
const CNPJ_CLIENTE = "99888777000100"; // fictício com dígitos válidos: o cadastro recusa CNPJ inválido
const NOME_CLIENTE = "Cliente Listas Ltda";
const ROTULO_MENU = "Importar de notas fiscais (XML)";
const INTERRUPTORES = ["Notas fiscais", "Clientes", "Produtos", "Fornecedores", "Transportadoras"];

const casos = [
  { lista: "/cadastros/clientes", cadastrar: "clientes", interruptor: "Clientes" },
  { lista: "/cadastros/fornecedores", cadastrar: "fornecedores", interruptor: "Fornecedores" },
  { lista: "/cadastros/transportadoras", cadastrar: "transportadoras", interruptor: "Transportadoras" },
  { lista: "/itens/produtos", cadastrar: "produtos", interruptor: "Produtos" },
];

const configLoja = configFiscal("Mercado Listas Ltda", "Mercado Listas");

/** Um XML de NF-e emitida pela loja para o cliente de teste; a nota não entra na lista quando o interruptor «Notas fiscais» está desligado. */
const xmlCliente = () => Buffer.from(xmlNota(CNPJ_LOJA, "Mercado Listas Ltda", CNPJ_CLIENTE, NOME_CLIENTE, 701));

test.describe.serial("Importar de notas fiscais (XML) pelas listas", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let erros: string[];
  test.beforeAll(async ({ browser }, info) => {
    EMAIL = emailUnico("importa.listas", info);
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("cadastra a empresa e a configuração fiscal da loja", async () => {
    await cadastrarEmpresa(page, `Mercado Listas ${run}`, EMAIL, { nome: "Admin Listas" });
    api = await apiLogada(page.request, EMAIL, { senha: SENHA });
    await api.put("/fiscal/config", configLoja);
  });

  test("o item aparece no menu Mais de cada lista e abre o importador só com o interruptor dela", async () => {
    for (const caso of casos) {
      await page.goto(caso.lista);
      await page.getByRole("button", { name: "Mais", exact: true }).click();
      const item = page.getByRole("link", { name: ROTULO_MENU, exact: true });
      await expect(item).toBeVisible();
      await item.click();
      await expect(page).toHaveURL(new RegExp(`/fiscal/importar-xml\\?cadastrar=${caso.cadastrar}$`));
      for (const rotulo of INTERRUPTORES) {
        await expect(page.getByRole("switch", { name: rotulo, exact: true })).toHaveAttribute("aria-checked", String(rotulo === caso.interruptor));
      }
      await page.getByRole("link", { name: "Voltar para a lista", exact: true }).click();
      await expect(page).toHaveURL(new RegExp(`${caso.lista}$`));
    }
  });

  test("sem o parâmetro, o importador segue com todos os interruptores ligados", async () => {
    await page.goto("/fiscal/importar-xml");
    await expect(page.getByRole("heading", { name: "Importar XML" })).toBeVisible();
    for (const rotulo of INTERRUPTORES) {
      await expect(page.getByRole("switch", { name: rotulo, exact: true })).toHaveAttribute("aria-checked", "true");
    }
    await expect(page.getByRole("link", { name: "Voltar para a lista", exact: true })).toHaveCount(0);
  });

  test("importar pela lista de clientes cria o cliente uma única vez", async () => {
    await page.goto("/cadastros/clientes");
    await page.getByRole("button", { name: "Mais", exact: true }).click();
    await page.getByRole("link", { name: ROTULO_MENU, exact: true }).click();
    await expect(page.getByRole("switch", { name: "Notas fiscais", exact: true })).toHaveAttribute("aria-checked", "false");

    const envio = () => page.waitForResponse((r) => r.request().method() === "POST" && r.url().includes("/fiscal/nfe/importar-xml"));
    const primeira = envio();
    await page.getByTestId("arquivos-xml").setInputFiles([{ name: "cliente.xml", mimeType: "text/xml", buffer: xmlCliente() }]);
    expect((await primeira).ok()).toBeTruthy();
    await expect(page.getByTestId("resultado-importacao")).toBeVisible();
    expect((await api.get(`/clientes?q=${encodeURIComponent("Listas Ltda")}`)).total).toBe(1);

    // a mesma nota de novo: o cliente já existe e não pode ser duplicado
    const segunda = envio();
    await page.getByTestId("arquivos-xml").setInputFiles([{ name: "cliente.xml", mimeType: "text/xml", buffer: xmlCliente() }]);
    expect((await segunda).ok()).toBeTruthy();
    await expect(page.getByTestId("resultado-importacao")).toBeVisible();
    expect((await api.get(`/clientes?q=${encodeURIComponent("Listas Ltda")}`)).total).toBe(1);
  });

  test("o importador filtrado cabe na tela sem rolagem lateral", async () => {
    await page.goto("/fiscal/importar-xml?cadastrar=produtos");
    await expect(page.getByRole("heading", { name: "Importar XML" })).toBeVisible();
    // toque (celular e tablet): sem rolagem lateral nem alvo menor que 44 px
    if (test.info().project.use.isMobile) await verificaLayout(page);
  });
});
