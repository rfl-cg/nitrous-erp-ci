import { FileArchive } from "@phosphor-icons/react";
import { lazy, Suspense, type ReactNode } from "react";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { useModoUI } from "../../shell/modo-ui";
import { useCan } from "../../lib/session";

// A janela do pacote do contador (YT-05) só baixa quando alguém a abre: nada disto entra no JS inicial.
const PacoteContador = lazy(() => import("./PacoteContador"));

/**
 * Entrada do pacote do contador nas listas do Fiscal. No computador é um botão no cabeçalho; no tablet e no
 * celular fica em «Mais ações» (`menuItem`). `janela` vai uma vez no fim da página.
 */
export function usePacoteContador(opcoes: { semMenu?: boolean } = {}) {
  const can = useCan();
  const modo = useModoUI();
  const [aberto, setAberto] = useEstadoDaTela("pacote-contador:aberto", false);
  const pode = can("fiscal.pacote_contador");
  const botao: ReactNode =
    pode && (modo === "desktop" || opcoes.semMenu) ? (
      <button className="btn" onClick={() => setAberto(true)} data-testid="abrir-pacote-contador">
        <FileArchive className="ic" />
        Pacote do contador
      </button>
    ) : null;
  const menuItem = (fechar: () => void): ReactNode =>
    pode && modo !== "desktop" ? (
      <button className="it" onClick={() => (fechar(), setAberto(true))} data-testid="abrir-pacote-contador-menu">
        <FileArchive className="ic" />
        Pacote do contador
      </button>
    ) : null;
  const janela: ReactNode = aberto ? (
    <Suspense fallback={null}>
      <PacoteContador onClose={() => setAberto(false)} />
    </Suspense>
  ) : null;
  /** Abre a janela por um caminho próprio da vista (folha do celular). */
  const abrir = () => setAberto(true);
  return { botao, menuItem, janela, pode, abrir };
}
