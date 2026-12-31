#!/usr/bin/env node
// LOGS-01: «Logs do sistema» usa o mesmo texto das telas de histórico (`apps/web/src/lib/auditoria-rotulos.ts`). Este script copia
// esses mapas para o dicionário do servidor (`api/internal/platform/rotuloslog/telas.json`), que vale para a tela, o arquivo e o MCP.
// Uso: `node scripts/gerar-rotulos-logs.mjs` depois de mexer nos mapas. O teste `gerar-rotulos-logs.test.mjs` reprova o arquivo antigo.
import { writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

export const SAIDA = fileURLToPath(new URL("../api/internal/platform/rotuloslog/telas.json", import.meta.url));

export async function gerar() {
  const r = await import("../apps/web/src/lib/auditoria-rotulos.ts");
  // entidade -> mapa de ações da tela que a lista (ROTULOS_PEDIDO fica de fora: as frases continuam «O documento …»)
  const telas = {
    lancamento: r.ROTULOS_LANCAMENTO,
    cliente: r.ROTULOS_CLIENTE, fornecedor: r.ROTULOS_CLIENTE, transportadora: r.ROTULOS_CLIENTE,
    politica: r.ROTULOS_ACESSO, grupo_acesso: r.ROTULOS_ACESSO, rede_conhecida: r.ROTULOS_ACESSO, sessao: r.ROTULOS_ACESSO,
    delegacao: r.ROTULOS_ACESSO, suporte: r.ROTULOS_ACESSO,
    acesso_emergencia: r.ROTULOS_SEGURANCA, anomalias_config: r.ROTULOS_SEGURANCA, usuario_acesso: r.ROTULOS_SEGURANCA,
    ia: r.ROTULOS_IA,
    chave: r.ROTULOS_CHAVE,
  };
  const ordenado = (o) => Object.fromEntries(Object.entries(o).sort(([a], [b]) => (a < b ? -1 : 1)));
  return JSON.stringify({ entidades: ordenado({ ...r.ROTULOS_ENTIDADE_ACESSO, chave: "Chave de API" }), acoes: ordenado(Object.fromEntries(Object.entries(telas).map(([e, m]) => [e, ordenado(m)]))) }, null, 2) + "\n";
}

if (process.argv[1] === fileURLToPath(import.meta.url)) writeFileSync(SAIDA, await gerar());
