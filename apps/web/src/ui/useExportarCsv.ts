import { useRef, useState } from "react";
import { exportarUmaVez } from "../lib/csv";
import { useToast } from "./ui";

/**
 * ROB-29b: o único jeito de rodar uma exportação de planilha nas telas. Devolve `exportar` (ignora o clique enquanto a
 * anterior roda, avisa «Preparando a planilha…» depois de 1 s e mostra o erro em `toast`) e `exportando`, para o botão
 * ficar `disabled` com «Exportando…» (ou o item de menu `aria-disabled`). O núcleo, testado em node, é `exportarUmaVez`.
 */
export function useExportarCsv(gerar: () => Promise<void>, mensagemErro: string) {
  const toast = useToast();
  const guarda = useRef({ emAndamento: false });
  const [exportando, setExportando] = useState(false);
  const exportar = () => exportarUmaVez(guarda.current, gerar, { mensagemErro, aoMudar: setExportando, avisar: toast });
  return { exportar, exportando };
}
