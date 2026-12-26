// Testa o scripts/check-rotulos-auditoria.mjs com Go e TS sintéticos. Rode: node --test scripts/check-rotulos-auditoria.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { acoesDeAprovacao, acoesDoGo, chavesDoMapa, semRotulo } from "./check-rotulos-auditoria.mjs";

const LANC = '"lancamento"';
const MAPA = `export const ROTULOS_LANCAMENTO: Record<string, string> = {
  criado: "Lançamento criado",
  conciliado: "Conciliado com o extrato",
  ...ROTULOS_ANEXO,
  envio_enviado: "Enviado",
};`;
const ANEXO = `export const ROTULOS_ANEXO: Record<string, string> = {\n  anexo_adicionado: "Anexo adicionado",\n};`;

test("acoesDoGo lê entidade e ação, inclusive prefixo e ação em variável", () => {
  const go = [
    'return audit.Log(ctx, tx, "lancamento", x.ID, "conciliado", map[string]any{"a": 1})',
    'audit.Log(ctx, tx, "lancamento", id, "envio_"+status, nil)',
    'audit.Log(ctx, tx, "lancamento", id, acao, nil)',
    'audit.Log(ctx, tx, "pedido", id, "assinado", nil)',
    '// audit.Log(ctx, tx, "lancamento", id, "comentado", nil)',
  ].join("\n");
  assert.deepEqual(acoesDoGo(go, LANC).map((a) => [a.acao, a.prefixo]), [["conciliado", false], ["envio_", true]]);
});

test("chavesDoMapa traz as chaves próprias e as do espalhamento", () => {
  const c = chavesDoMapa(MAPA, "ROTULOS_LANCAMENTO", { ROTULOS_ANEXO: ANEXO });
  assert.deepEqual([...c].sort(), ["anexo_adicionado", "conciliado", "criado", "envio_enviado"]);
  assert.throws(() => chavesDoMapa(MAPA, "OUTRO"));
});

test("ação nova no Go sem rótulo reprova; as rotuladas passam", () => {
  const chaves = chavesDoMapa(MAPA, "ROTULOS_LANCAMENTO", { ROTULOS_ANEXO: ANEXO });
  const go = 'audit.Log(ctx, tx, "lancamento", id, "criado", nil)\naudit.Log(ctx, tx, "lancamento", id, "pix_api_pago", nil)\naudit.Log(ctx, tx, "lancamento", id, "pix_api_pago", nil)';
  assert.deepEqual(semRotulo(acoesDoGo(go, LANC), chaves).map((a) => a.acao), ["pix_api_pago"]);
});

test("prefixo envio_ passa pela regra do prefixo; sem chave com o prefixo, reprova", () => {
  const go = 'audit.Log(ctx, tx, "lancamento", id, "envio_"+status, nil)';
  assert.deepEqual(semRotulo(acoesDoGo(go, LANC), chavesDoMapa(MAPA, "ROTULOS_LANCAMENTO", { ROTULOS_ANEXO: ANEXO })), []);
  assert.equal(semRotulo(acoesDoGo(go, LANC), new Set(["criado"])).length, 1);
});

test("a entidade de cliente pega string(papel)", () => {
  const ent = '"cliente"|string\\((?:papel|Cliente)\\)';
  const go = 'audit.Log(ctx, tx, string(papel), id, "criado", nil)\naudit.Log(ctx, tx, "cliente", id, "x_y", nil)\naudit.Log(ctx, tx, "pedido", id, "z", nil)';
  assert.deepEqual(acoesDoGo(go, ent).map((a) => a.acao), ["criado", "x_y"]);
});

const APROVACAO = `
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return s.registrar(ctx, tx, out, eventos.AprovacaoSolicitada, "solicitada", map[string]any{"motivo": m})
	})
		novo, tipoEv, acao := "rejeitada", eventos.AprovacaoRejeitada, "rejeitada"
		if aprova {
			novo, tipoEv, acao = "aprovada", eventos.AprovacaoAprovada, "aprovada"
		}
	if err := audit.Log(ctx, tx, entidadeAlvo, a.AlvoID, "aprovacao_"+acao, map[string]any{"aprovacao_id": a.ID}); err != nil {`;

test("aprovação: lista as três ações aprovacao_<acao>; ação nova sem rótulo reprova", () => {
  const acoes = acoesDeAprovacao(APROVACAO);
  assert.deepEqual(acoes.map((a) => a.acao).sort(), ["aprovacao_aprovada", "aprovacao_rejeitada", "aprovacao_solicitada"]);
  const mapa = `export const ROTULOS_LANCAMENTO = {\n  aprovacao_solicitada: "x",\n  aprovacao_aprovada: "y",\n};`;
  assert.deepEqual(semRotulo(acoes, chavesDoMapa(mapa, "ROTULOS_LANCAMENTO")).map((a) => a.acao), ["aprovacao_rejeitada"]);
  assert.deepEqual(acoesDeAprovacao(APROVACAO.replace('"solicitada"', '"cancelada"')).map((a) => a.acao).includes("aprovacao_cancelada"), true);
});

test("aprovação: sem a chamada com entidadeAlvo não há nada a cobrar; chamada sem ação literal é erro", () => {
  assert.deepEqual(acoesDeAprovacao('audit.Log(ctx, tx, "aprovacao", a.ID, acao, dados)'), []);
  assert.throws(() => acoesDeAprovacao('audit.Log(ctx, tx, entidadeAlvo, a.AlvoID, "aprovacao_"+acao, nil)'));
});

test("UX-38: o teto de pedido e cliente chegou a zero (o arquivo fica vazio) e o guarda confere os mapas do lib", async () => {
  const { readFileSync } = await import("node:fs");
  assert.deepEqual(JSON.parse(readFileSync(new URL("./check-rotulos-auditoria.teto.json", import.meta.url), "utf8")), {});
  const lib = readFileSync(new URL("../apps/web/src/lib/auditoria-rotulos.ts", import.meta.url), "utf8");
  const anexo = { ROTULOS_ANEXO: lib };
  assert.ok(chavesDoMapa(lib, "ROTULOS_PEDIDO", anexo).has("assinado"));
  const cliente = chavesDoMapa(lib, "ROTULOS_CLIENTE", anexo);
  for (const a of ["venda_liberada", "venda_liberada_gerente", "venda_importada_cliente_bloqueado", "anexo_adicionado"]) assert.ok(cliente.has(a), a);
});

test("a trilha traduz os eventos de emergência e mudanças de permissão e de detecção", async () => {
  const { readFileSync } = await import("node:fs");
  const fonte = readFileSync(new URL("../apps/web/src/lib/auditoria-rotulos.ts", import.meta.url), "utf8");
  const rotulos = chavesDoMapa(fonte, "ROTULOS_SEGURANCA");
  for (const acao of ["iniciada", "encerrada", "revisada", "alterada", "grupos_alterados", "ajustes_alterados"]) {
    assert.ok(rotulos.has(acao), acao);
  }
});

test("acesso tem rótulos para as ações variáveis de grupo, aparelho e recusa de entrada", async () => {
  const { readFileSync } = await import("node:fs");
  const ler = (nome) => readFileSync(new URL("../" + nome, import.meta.url), "utf8");
  const chaves = chavesDoMapa(ler("apps/web/src/lib/auditoria-rotulos.ts"), "ROTULOS_ACESSO");
  const recusas = ler("api/internal/iam/sessoes_aparelhos.go").match(/entrada_recusada_[a-z_]+/g);
  assert.ok(recusas?.includes("entrada_recusada_aparelho_bloqueado"));
  assert.ok(recusas.includes("entrada_recusada_limite_de_sessoes"));
  for (const acao of [...recusas, "duas_etapas_dispensada", "duas_etapas_exigida", "aparelho_confiado", "aparelho_desconfiado"]) {
    assert.ok(chaves.has(acao), acao);
  }
});

test("o Assistente identifica avaliações, preferências e alterações de recursos", async () => {
  const { readFileSync } = await import("node:fs");
  const lib = readFileSync(new URL("../apps/web/src/lib/auditoria-rotulos.ts", import.meta.url), "utf8");
  const ia = chavesDoMapa(lib, "ROTULOS_IA");
  for (const a of ["recursos", "joinha", "memoria_salva", "memoria_apagada"]) assert.ok(ia.has(a), a);
});

test("a trilha de acesso dá nome às áreas de política, grupo, rede e sessão", async () => {
  const { readFileSync } = await import("node:fs");
  const lib = readFileSync(new URL("../apps/web/src/lib/auditoria-rotulos.ts", import.meta.url), "utf8");
  const audit = readFileSync(new URL("../api/internal/platform/audit/audit.go", import.meta.url), "utf8");
  const naTrilha = audit.match(/case ("grupo_acesso"[^\n]*):/)[1].match(/[a-z_]+/g);
  const rotulos = chavesDoMapa(lib, "ROTULOS_DOMINIO_TRILHA", { ROTULOS_ENTIDADE_ACESSO: lib });
  for (const area of [...naTrilha, "politica", "grupo_acesso", "rede_conhecida", "sessao", "aprovacao"]) {
    assert.ok(rotulos.has(area), area);
  }
});

test("a ficha da NFS-e tem rótulo para a substituição, o link e o envio incerto", async () => {
  const { readFileSync } = await import("node:fs");
  const lib = readFileSync(new URL("../apps/web/src/lib/auditoria-rotulos.ts", import.meta.url), "utf8");
  const chaves = chavesDoMapa(lib, "ROTULOS_NOTA_SERVICO", { ROTULOS_ANEXO: lib });
  for (const a of ["substituicao_iniciada", "substituida", "substituicao_ligada", "substituicao_desligada", "obra_ligada", "obra_desligada", "ibscbs_producao_ligada", "ibscbs_producao_desligada", "ibscbs_homologacao_ligada", "ibscbs_homologacao_desligada", "leiaute102_homologacao_ligada", "leiaute102_homologacao_desligada", "leiaute102_producao_ligada", "leiaute102_producao_desligada", "link_enviado_whatsapp", "envio_incerto"]) assert.ok(chaves.has(a), a);
});
