import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { aplicarTema, medirLayout, semRolagemLateral } from "./helpers/layout";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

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
