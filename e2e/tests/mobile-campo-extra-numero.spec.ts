import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { abrirParte, botaoSalvarCadastro } from "./helpers/cadastro";

// sobras-55: o campo extra numérico aparece em pt-BR no formulário e lê o que se digita como o filtro («1.000» é mil).

const run = Date.now().toString(36);

test("campo extra numérico: salvar sem tocar não muda o valor e «1.000» digitado é mil", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "numero55", empresa: `Numero ${info.project.name} ${run}`, nome: "Dono Número" }, info);
  const campo = (await post("/campos-extras", { entidade: "cliente", nome: "Área do salão", tipo: "numero" })).id as string;
  const id = (await post("/clientes", { tipo_pessoa: "PJ", nome: "Padaria Número", razao_social: "Padaria Número Ltda", campos_extras: { [campo]: 1.234 } })).id as string;
  const gravado = async () => (await get(`/clientes/${id}`)).campos_extras[campo];

  await entrar(page, email, { aguardarSaida: true });
  await fazerDepois(page);
  const area = page.getByLabel("Área do salão");
  const abrir = async () => {
    await page.goto(`/cadastros/clientes/${id}/editar`);
    await abrirParte(page, "Complementos"); // CEL-04: no celular o formulário é por partes
  };
  const salvar = async () => {
    await botaoSalvarCadastro(page).click();
    await expect(page).toHaveURL(new RegExp(`/cadastros/clientes/${id}$`));
  };

  await abrir();
  await expect(area).toHaveValue("1,234");
  await area.focus(); // entrar e sair do campo não muda nada
  await area.blur();
  await salvar();
  expect(await gravado()).toBe(1.234);

  await abrir();
  await area.fill("1.000");
  await salvar();
  expect(await gravado()).toBe(1000);

  // o número guardado volta com o milhar; em foco sai sem o ponto
  await abrir();
  await expect(area).toHaveValue("1.000");
  await area.focus();
  await expect(area).toHaveValue("1000");
  await semRolagemLateral(page, { repetir: true });
});
