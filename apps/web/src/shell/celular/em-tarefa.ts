// CEL-01: numa tarefa, o rodapé dela (salvar, decidir, ações em lote) toma o lugar da barra de baixo. As telas de hoje não
// avisam ninguém: a casca vê o rodapé aparecer na página.
import { useSyncExternalStore } from "react";

const RODAPES = ".savebar, .asst-ab, .lote-cartoes, .am-decisao, .empresa-acoes, .cv-savebar, .cv-bulk, .cel-rodape";

function assinar(avisar: () => void) {
  const observador = new MutationObserver(avisar);
  observador.observe(document.body, { childList: true, subtree: true });
  return () => observador.disconnect();
}

export const useEmTarefa = () => useSyncExternalStore(assinar, () => !!document.querySelector(RODAPES), () => false);
