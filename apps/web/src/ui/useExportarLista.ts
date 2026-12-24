import { urlExportacao, type FormatoExportacao } from "../lib/urlExportacao";
import { useExportacao } from "./useExportacao";

// DUP-240: `exportar(formato)` das listas de pessoas e de itens: monta a URL (`urlExportacao`) e baixa com `useBaixarArquivo`.
// Devolve também `baixar` e `baixando`, para a tela que tem outro arquivo no mesmo menu (ex.: «Exportar e-mails»).
export function useExportarLista({ rota, sort, f, ignorar }: { rota: string; sort: { campo: string; ordem: string }; f: Record<string, string>; ignorar?: readonly string[] }) {
  const { baixar, baixando, node } = useExportacao();
  const exportar = (formato: FormatoExportacao) => baixar(urlExportacao(rota, formato, sort, f, ignorar), { sucesso: "Arquivo exportado", falha: "Não foi possível exportar." });
  return { exportar, baixar, baixando, node };
}
