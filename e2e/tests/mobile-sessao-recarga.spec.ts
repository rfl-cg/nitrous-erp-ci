import { expect, test } from "@playwright/test";
import { cadastrarEmpresaNova } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// S-07: a renovação da sessão (POST /v1/auth/refresh, a cada carga completa) não pode derrubar o usuário
// quando a navegação aborta a resposta. Roda no desktop e nos perfis de celular e tablet.

test("sessão: carga dupla em sequência (goto seguido de goto) não derruba a sessão", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info);
  const p = await ctx.newPage();
  await cadastrarEmpresaNova(p, "Sessao Recarga", "sessao");
  for (let i = 0; i < 5; i++) {
    // a primeira carga é interrompida pela segunda, no meio do /auth/refresh
    await p.goto("/cadastros/funcionarios", { waitUntil: "commit" });
    await p.goto("/", { waitUntil: "commit" });
    await expect(p.getByRole("heading", { level: 1 })).toContainText("Dona");
    await expect(p).not.toHaveURL(/\/login/);
  }
  await ctx.close();
});

test("sessão: resposta do refresh perdida (rede ou navegação) não derruba a sessão na carga seguinte", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info);
  const p = await ctx.newPage();
  await cadastrarEmpresaNova(p, "Sessao Perdida", "sessao");
  for (let i = 0; i < 3; i++) {
    const cookieRefresh = async () => (await ctx.cookies()).find((cookie) => cookie.name === "nitrous_refresh")?.value;
    const original = await cookieRefresh();
    expect(original).toBeTruthy();

    // A requisição isolada chega ao servidor, mas o Set-Cookie da resposta não chega ao navegador.
    let upstream: { status: number; cookie?: string } | undefined;
    await p.route("**/v1/auth/refresh", async (route) => {
      const chamada = route.request();
      const resposta = await request.fetch(chamada, {
        headers: { ...await chamada.allHeaders(), cookie: "nitrous_refresh=" + original },
      });
      await route.abort("failed");
      upstream = { status: resposta.status(), cookie: resposta.headers()["set-cookie"] };
    }, { times: 1 });
    await p.goto("/", { waitUntil: "load" });
    await expect.poll(() => upstream?.status).toBe(200);
    expect(upstream?.cookie).toMatch(/^nitrous_refresh=[^;]+;/);
    expect(upstream?.cookie).not.toContain("nitrous_refresh=" + original + ";");
    expect(await cookieRefresh()).toBe(original);
    // próxima carga: o cookie antigo (rotado há segundos) ainda obtém sessão
    await p.goto("/");
    await expect(p.getByRole("heading", { level: 1 })).toContainText("Dona");
    await expect(p).not.toHaveURL(/\/login/);
  }
  await ctx.close();
});
