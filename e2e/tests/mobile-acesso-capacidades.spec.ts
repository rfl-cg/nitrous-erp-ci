import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";

// PERM-29: «o que esta pessoa pode fazer, e por quê» (a matriz de outra pessoa, na aba «Pessoas») e «o que eu posso fazer, e por quê»
// (em Segurança, para qualquer pessoa). Só leitura.

test("capacidades com o porquê: de outra pessoa e as próprias", async ({ page, request, browser }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "capacidades", empresa: "Capacidades E2E", nome: "Gestora Capacidades", base }, info);
  const catalogo = (await get("/permissoes")) as { itens: { chave: string }[] }[];
  const chaves = catalogo.flatMap((m) => m.itens.map((i) => i.chave));
  const tem = chaves.find((c) => c.endsWith(".criar"))!;
  const nao = chaves.find((c) => c.endsWith(".excluir"))!;
  const grupo = (await post("/grupos-acesso", { nome: "Caixa capacidades", permissoes: [tem] })) as { id: string };
  const lojaId = ((await get("/lojas")) as { id: string }[])[0].id;
  const emailPessoa = emailUnico("pessoa-capacidades", info);
  await post("/funcionarios", { nome: "Pessoa Capacidades", email: emailPessoa, lojas: [lojaId], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });

  await entrar(page, email, { exato: true, titulo: "Gestora" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "Pessoas" }).click();
  await page.getByTestId(`pessoa-${emailPessoa}`).getByRole("button", { name: "Acesso", exact: true }).click();
  const matriz = page.getByTestId("acesso-pessoa-modal").getByTestId("ap-efetivo");
  await expect(matriz.getByRole("heading", { name: "Permissões desta pessoa e respectivas origens" })).toBeVisible();
  await matriz.getByTestId("ap-efetivo-busca").fill(nao);
  const porque = matriz.getByTestId(`ap-efetivo-${nao}-porque`);
  if (perfil(info).toque) conferirAlturaDeToque((await porque.boundingBox())!.height);
  await porque.click();
  await expect(matriz.getByTestId(`ap-porque-${nao}`)).toContainText("Negado");
  await semRolagemLateral(page);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `rolagem lateral (${tema})` });
  }

  // a própria pessoa, sem permissão de segurança: vê o que pode e pergunta por que não pode
  const ctx = await contextoDoPerfil(browser, info);
  const dela = await ctx.newPage();
  await entrar(dela, emailPessoa, { exato: true, aguardarSaida: true });
  await dela.goto("/configuracoes/seguranca?aba=sessoes");
  const meu = dela.getByTestId("meu-acesso");
  await meu.getByTestId("meu-acesso-busca").fill(tem);
  await meu.getByTestId(`ap-efetivo-${tem}-porque`).click();
  await expect(meu.getByTestId(`ap-porque-${tem}`)).toContainText("Permitido");
  await meu.getByTestId("meu-acesso-acao").selectOption(nao);
  await expect(meu.getByTestId(`ap-porque-${nao}`)).toContainText("Negado");
  await semRolagemLateral(dela);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(dela, tema);
    await semRolagemLateral(dela, { mensagem: `rolagem lateral (${tema})` });
  }
  await ctx.close();
});
