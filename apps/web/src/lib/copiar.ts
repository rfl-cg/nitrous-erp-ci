/**
 * Copia texto para a área de transferência. Usa a API assíncrona quando o contexto é seguro
 * (HTTPS ou localhost). Sem ela, ou se o navegador recusar, cai no `document.execCommand("copy")`
 * com um campo de texto temporário (o caminho antigo, que ainda funciona em HTTP na rede local).
 * Devolve se deu certo; quem chama decide o aviso.
 */
export type AmbienteCopia = {
  clipboard?: { writeText(texto: string): Promise<void> };
  seguro?: boolean;
  doc?: Pick<Document, "createElement" | "body" | "execCommand" | "activeElement">;
};

const ambienteDoNavegador = (): AmbienteCopia =>
  typeof window === "undefined"
    ? {}
    : { clipboard: navigator.clipboard, seguro: window.isSecureContext, doc: document };

export async function copiarTexto(texto: string, amb: AmbienteCopia = ambienteDoNavegador()): Promise<boolean> {
  if (amb.clipboard && amb.seguro) {
    try {
      await amb.clipboard.writeText(texto);
      return true;
    } catch {
      // melhor-esforço: o navegador recusou (permissão, foco): tenta o plano B abaixo
    }
  }
  return copiarComSelecao(texto, amb.doc);
}

function copiarComSelecao(texto: string, doc: AmbienteCopia["doc"]): boolean {
  if (!doc) return false;
  // O foco volta para onde estava (ex.: campo dentro de modal ou folha), mesmo se a cópia falhar.
  const anterior = (doc.activeElement ?? null) as HTMLElement | null;
  let campo: HTMLTextAreaElement | undefined;
  let anexado = false;
  try {
    campo = doc.createElement("textarea");
    campo.value = texto;
    campo.setAttribute("readonly", "");
    campo.style.position = "fixed";
    campo.style.opacity = "0";
    campo.style.top = "0";
    doc.body.appendChild(campo);
    anexado = true;
    campo.focus();
    campo.select();
    campo.setSelectionRange(0, texto.length);
    return doc.execCommand("copy");
  } catch {
    // melhor-esforço: o navegador recusou o plano B; quem chama recebe false e mostra o aviso de falha
    return false;
  } finally {
    if (campo && anexado) doc.body.removeChild(campo);
    anterior?.focus?.();
  }
}
