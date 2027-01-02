// DUP-127. A impressão dos documentos passa por lib/documentos.ts.
import { fileURLToPath } from "node:url";
import { rodarProibido } from "./lib/proibido.mjs";

export const impressao = {
  pasta: "apps/web/src",
  padroes: [/\bwindow\s*\.\s*print\s*\(/],
  excecoes: {
    "apps/web/src/lib/documentos.ts": "implementação da impressão",
    "apps/web/src/pages/relatorios/relatorioRegras.tsx": "expande o relatório antes de imprimir (regras das duas vistas)",
    "apps/web/src/pages/relatorios/clientesInativosRegras.ts": "expande a lista antes de imprimir (regras das duas vistas)",
    "apps/web/src/pages/relatorios/Personalizados.tsx": "impressão direta do relatório personalizado",
  },
  mensagem: "Use agendarImpressao, imprimirComLink ou imprimirDocumento em lib/documentos.ts.",
  ok: "Impressão de documentos centralizada.",
};

if (process.argv[1] === fileURLToPath(import.meta.url)) rodarProibido(impressao);
