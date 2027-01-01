// A folha que sobe de baixo no celular (CEL-02). É a `ui/Sheet` de sempre (camadas, foco preso, Esc, «voltar» do
// aparelho, teclado aberto, saída), com o cabeçalho e o corpo do desenho e o arrasto que segue o dedo (`useArrasto`).
// Uma folha pode abrir outra por cima (uma vez): a de cima é a que fecha com Esc e «voltar».
import { X, type Icon } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { Sheet } from "../Sheet";
import { Button } from "../ui";
import { useArrasto } from "./useArrasto";
import "./celular.css";
import "./folha.css";

export type FolhaProps = {
  aberta: boolean;
  titulo: string;
  onFechar: () => void;
  children: ReactNode;
  /** Botões do pé («Limpar», «Exibir 14 vendas»). */
  rodape?: ReactNode;
  /** Marca o corpo com o pé, para o teste achar o conteúdo e o «Fechar» do rodapé. */
  testid?: string;
};

export function Folha({ aberta, titulo, onFechar, children, rodape, testid }: FolhaProps) {
  const toque = useModoUI() !== "desktop";
  const arrasto = useArrasto(onFechar);
  if (!toque)
    return (
      <Sheet open={aberta} onClose={onFechar} title={titulo} footer={rodape}>
        {children}
      </Sheet>
    );
  return (
    <Sheet open={aberta} onClose={onFechar} title={titulo} bare classe="cel cel-folha" alca={arrasto}>
      <header className="cel-folha-topo" {...arrasto}>
        <h2>{titulo}</h2>
        <button type="button" className="cel-topo-bt" aria-label="Fechar" onClick={onFechar}>
          <X aria-hidden="true" />
        </button>
      </header>
      {/* sem caixa própria (`display: contents`): corpo e pé seguem filhos da folha no desenho e no arrasto */}
      <div className="cel-folha-miolo" data-testid={testid}>
        <div className="cel-folha-corpo">{children}</div>
        {rodape && <footer>{rodape}</footer>}
      </div>
    </Sheet>
  );
}

export type FolhaDeFiltrosProps = Omit<FolhaProps, "rodape" | "titulo"> & {
  titulo?: string;
  onLimpar: () => void;
  onAplicar: () => void;
  /** Diz o que vai aparecer («Exibir 14 vendas»). */
  rotuloAplicar?: string;
};

export function FolhaDeFiltros({ titulo = "Filtrar", onLimpar, onAplicar, rotuloAplicar = "Aplicar filtros", ...folha }: FolhaDeFiltrosProps) {
  return (
    <Folha
      {...folha}
      titulo={titulo}
      rodape={
        <>
          <Button type="button" className="cel-bt alto" onClick={onLimpar}>
            Limpar
          </Button>
          <Button type="button" className="cel-bt primary alto" onClick={onAplicar}>
            {rotuloAplicar}
          </Button>
        </>
      }
    />
  );
}

export type AcaoDaFolha = {
  rotulo: string;
  icone?: Icon;
  aoTocar: () => void;
  perigo?: boolean;
  /** `data-testid` da linha. */
  testid?: string;
  /** A ação continua à vista, sem valer agora; `motivo` diz por quê. */
  desabilitada?: boolean;
  motivo?: string;
};

/** As ações secundárias de uma ficha ou de uma seleção, uma por linha. Tocar fecha a folha e faz a ação. */
export function FolhaDeAcoes({ aberta, titulo = "Mais ações", onFechar, acoes }: { aberta: boolean; titulo?: string; onFechar: () => void; acoes: readonly AcaoDaFolha[] }) {
  return (
    <Folha aberta={aberta} titulo={titulo} onFechar={onFechar}>
      <ul className="cel-acoes">
        {acoes.map(({ rotulo, icone: Icone, aoTocar, perigo, testid, desabilitada, motivo }) => (
          <li key={rotulo}>
            <button
              type="button"
              className={perigo ? "perigo" : undefined}
              data-testid={testid}
              disabled={desabilitada}
              onClick={() => {
                onFechar();
                aoTocar();
              }}
            >
              {Icone && <Icone aria-hidden="true" />}
              <span>
                {rotulo}
                {motivo && <small>{motivo}</small>}
              </span>
            </button>
          </li>
        ))}
      </ul>
    </Folha>
  );
}
