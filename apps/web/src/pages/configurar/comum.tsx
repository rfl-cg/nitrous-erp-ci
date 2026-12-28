import { ArrowLeft, ArrowRight, Info } from "@phosphor-icons/react";
import { useEffect, type ReactNode } from "react";
import type { Schemas } from "@nitrous/api-client";
import type { IdPasso, PassoOnboarding, StatusOnboarding } from "./useOnboarding";

/** Telas do fluxo de quem administra, na ordem (1 a 13; a 14 é «Tudo pronto»). */
export const TELAS = ["ola", "cnpj", "segmento", "lojas", "marca", "dados", "receber", "notas", "equipe", "conectar", "proteger", "bolso", "tour"] as const;
/** Fluxo curto do convidado (ONB-03, §3), depois da senha. É também o que vê quem não administra a empresa. */
export const TELAS_CONVIDADO = ["foto", "proteger", "bolso", "tour"] as const;
export type TelaPasso = (typeof TELAS)[number] | "foto";
export type Tela = TelaPasso | "convite" | "retomar" | "pronto";

/** Passos que só existem no fluxo do convidado (a foto): não entram no «n de N» de quem administra. */
export const soDoConvidado = (id: string) => (TELAS_CONVIDADO as readonly string[]).includes(id) && !(TELAS as readonly string[]).includes(id);

/**
 * Onde a pessoa parou: o primeiro passo pendente e, sem pendente, o primeiro pulado, sempre entre os que têm tela no fluxo dela
 * (spec §10, item 3). Sai da lista de telas: tela nova entra sozinha.
 */
export const passoDeRetomada = (passos: PassoOnboarding[], fluxo: readonly string[]) => {
  const comTela = passos.filter((p) => p.permitido && fluxo.includes(p.id));
  return (comTela.find((p) => p.estado === "pendente") ?? comTela.find((p) => p.estado === "pulado"))?.id ?? "pronto";
};

export const primeiroNome = (nome: string) => nome.trim().split(/\s+/)[0] ?? "";

export type Ctx = {
  me: Schemas["Me"];
  loja: string;
  status: StatusOnboarding;
  /** Fluxo curto: convidado, ou quem não administra a empresa. */
  pessoal: boolean;
  /** Entrou por convite (a porta de entrada é «convite»). */
  convidado: boolean;
  /** Os passos do fluxo desta pessoa, na ordem, e onde ela parou. */
  passos: PassoOnboarding[];
  ondeParou: string;
  /** Algo está sendo salvo: o botão principal mostra o spinner e ignora o clique. */
  ocupado: boolean;
  /** A tela avisa que tem algo digitado e ainda não salvo (use `useTelaSuja`). */
  marcarSujo: (sujo: boolean) => void;
  /** Com algo digitado, pergunta se pode descartar; falso = a pessoa quer continuar editando. */
  descartar: () => Promise<boolean>;
  temVoltar: boolean;
  voltar: () => void;
  ir: (tela: Tela) => void;
  /** Roda `antes` (salvar a tela, se houver; `false` segura a pessoa na tela), marca o passo (feito, salvo `estado`) e vai para o próximo. */
  continuar: (antes?: () => Promise<boolean>, estado?: "feito" | "pulado") => Promise<void>;
  /** «Pular tudo» marca o que falta como pulado; «Terminar depois» não marca nada; «concluir» encerra. Os três levam ao Início. */
  sair: (acao: "pular" | "depois" | "concluir") => Promise<void>;
};

/** Com `suja`, «Voltar», «Pular», «Terminar depois» e sair da rota perguntam antes de descartar o que foi digitado. */
export function useTelaSuja({ marcarSujo }: Pick<Ctx, "marcarSujo">, suja: boolean) {
  useEffect(() => {
    marcarSujo(suja);
    return () => marcarSujo(false);
  }, [marcarSujo, suja]);
}

export const ehTelaPasso = (s: string | undefined): s is TelaPasso => !!s && ((TELAS as readonly string[]).includes(s) || s === "foto");

/** Para onde o chip «Continue configurando», o «Fazer agora» da retomada e o «Fazer» do resumo levam. */
export const destinoDoPasso = (id: string): { to: string; search: Record<string, string> } =>
  ({ to: "/configurar", search: { passo: ehTelaPasso(id) ? id : "retomar" } });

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

export const Seta = () => <ArrowRight className="ic arr" weight="bold" />;

/** O passo pede uma permissão que a pessoa não tem (spec §2): não conta no progresso e dá para seguir. */
export const semPermissao = (s: StatusOnboarding, id: IdPasso) => s.passos.find((p) => p.id === id)?.permitido === false;

export function TelaSemPermissao({ ctx, id, icone, titulo }: { ctx: Ctx; id: IdPasso; icone: ReactNode; titulo: string }) {
  return (
    <section className="cfg-scr" data-s={id}>
      <Corpo icone={icone} titulo={titulo} lead="Solicite ao administrador: o seu usuário não tem permissão para este passo.">
        <p className="cfg-note" data-testid="cfg-sem-permissao"><Info className="ic" /><span>Prossiga para o próximo passo. O administrador da empresa pode concluir este depois, sem perda do que já foi feito.</span></p>
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <button type="button" className="btn primary xl" disabled={ctx.ocupado} onClick={() => void ctx.continuar(undefined, "pulado")} data-testid="cfg-continuar">Continuar<Seta /></button>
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

/** Uma linha das listas de «Conectar» e «Proteger»: ícone, nome, o que faz e, à direita, a ação ou o estado. */
export function Linha({ icone, titulo, sub, id, children }: { icone: ReactNode; titulo: ReactNode; sub?: ReactNode; id: string; children?: ReactNode }) {
  return (
    <li data-linha={id}>
      <span className="sti" aria-hidden="true">{icone}</span>
      <span className="stt"><b>{titulo}</b>{sub && <small>{sub}</small>}</span>
      <span className="stv">{children}</span>
    </li>
  );
}

/** Sem a permissão do passo, ele não some: diz a quem pedir (spec §2). */
export const PedirAdmin = () => <span className="cfg-tag mut">Solicitar ao administrador</span>;

export const tituloDoPasso = (s: StatusOnboarding, id: IdPasso | string) => s.passos.find((p) => p.id === id)?.titulo ?? id;
