import { ArrowLeft, ArrowRight, Info } from "@phosphor-icons/react";
import { useEffect, type ReactNode } from "react";
import type { Schemas } from "@nitrous/api-client";
import type { IdPasso, StatusOnboarding } from "./useOnboarding";

/** Telas já construídas (ONB-01). As outras viram o resumo «fim» até a ONB-02 e a ONB-03. */
export const TELAS = ["ola", "cnpj", "segmento", "lojas", "marca", "dados", "receber", "notas", "equipe"] as const;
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
  /** Marca o passo como pulado e segue («Ainda não emito notas», «Pedir a quem administra»). */
  pular: () => Promise<void>;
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

/** As telas carregadas sob demanda só têm o título depois do pedaço chegar: o foco vai para ele aí. */
export function Focar() {
  useEffect(() => {
    if (document.activeElement === document.body) document.querySelector<HTMLElement>("[data-cfg-titulo]")?.focus({ preventScroll: true });
  }, []);
  return null;
}

export const Seta = () => <ArrowRight className="ic arr" weight="bold" />;

/** O passo pede uma permissão que a pessoa não tem (spec §2): não conta no progresso e dá para seguir. */
export const semPermissao = (s: StatusOnboarding, id: IdPasso) => s.passos.find((p) => p.id === id)?.permitido === false;

export function TelaSemPermissao({ ctx, id, icone, titulo }: { ctx: Ctx; id: IdPasso; icone: ReactNode; titulo: string }) {
  return (
    <section className="cfg-scr" data-s={id}>
      <Corpo icone={icone} titulo={titulo} lead="Pedir a quem administra: o seu usuário não tem permissão para este passo.">
        <p className="cfg-note" data-testid="cfg-sem-permissao"><Info className="ic" /><span>Siga para o próximo passo. Quem administra a empresa faz este depois, sem perder o que você já fez.</span></p>
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <button type="button" className="btn primary xl" disabled={ctx.ocupado} onClick={() => void ctx.pular()} data-testid="cfg-continuar">Continuar<Seta /></button>
      </Rodape>
    </section>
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
