import { ArrowLeft } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import type { Schemas } from "@nitrous/api-client";
import type { IdPasso, StatusOnboarding } from "./useOnboarding";

/** Telas já construídas (ONB-01). As outras viram o resumo «fim» até a ONB-02 e a ONB-03. */
export const TELAS = ["ola", "cnpj", "segmento", "lojas", "marca"] as const;
export type TelaPasso = (typeof TELAS)[number];
export type Tela = TelaPasso | "retomar" | "fim";

export type Ctx = {
  me: Schemas["Me"];
  loja: string;
  status: StatusOnboarding;
  /** Algo está sendo salvo: o botão principal mostra o spinner e ignora o clique. */
  ocupado: boolean;
  temVoltar: boolean;
  voltar: () => void;
  ir: (tela: Tela) => void;
  /** Roda `antes` (salvar a tela, se houver; `false` segura a pessoa na tela), marca o passo como feito e vai para o próximo. */
  continuar: (antes?: () => Promise<boolean>) => Promise<void>;
  /** «Pular tudo» marca o que falta como pulado; «Terminar depois» não marca nada. Os dois levam ao Início. */
  sair: (acao: "pular" | "depois") => Promise<void>;
};

export const ehTelaPasso = (s: string | undefined): s is TelaPasso => !!s && (TELAS as readonly string[]).includes(s);

export function Corpo({ icone, titulo, lead, extra, children }: { icone: ReactNode; titulo: ReactNode; lead?: ReactNode; extra?: string; children?: ReactNode }) {
  return (
    <div className={`cfg-body ${extra ?? ""}`.trim()}>
      <div className="cfg-ico" aria-hidden="true">{icone}</div>
      <h1 tabIndex={-1} data-cfg-titulo>{titulo}</h1>
      {lead && <p className="cfg-lead">{lead}</p>}
      {children}
    </div>
  );
}

/** Rodapé do cartão: «Voltar» só no computador (no celular é a seta do topo); o primeiro botão que vem depois fica à esquerda. */
export function Rodape({ ctx, children }: { ctx: Ctx; children: ReactNode }) {
  return (
    <footer className="cfg-foot">
      {ctx.temVoltar && <button type="button" className="btn ghost xl back-d" onClick={ctx.voltar} data-testid="cfg-voltar"><ArrowLeft className="ic" />Voltar</button>}
      {children}
    </footer>
  );
}

export const tituloDoPasso = (s: StatusOnboarding, id: IdPasso | string) => s.passos.find((p) => p.id === id)?.titulo ?? id;
