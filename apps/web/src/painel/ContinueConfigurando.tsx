// ONB-03: «Continue configurando» (docs/modulos/onboarding.md §5), o topo do mesmo quadro do checklist de implantação (YT-09): anel de
// porcentagem, o que falta da configuração inicial (um chip por passo), «Continuar» e «Ocultar» (a mesma preferência do quadro).
import { ArrowRight } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { destinoDoPasso } from "../pages/configurar/comum";
import type { StatusOnboarding } from "../pages/configurar/useOnboarding";
import { AnelPorcento } from "../ui/AnelPorcento";

/**
 * O que o cartão mostra, ou null quando não há o que mostrar. Quem já passou pela configuração nova vê o que falta (`acompanha`,
 * decidido pelo servidor). Além dele, só quem administra a empresa, enquanto o checklist não terminou (§8: a empresa antiga ganha o
 * cartão no Início). Assim ninguém que já usa o sistema passa a ver o quadro porque outra pessoa marcou um passo, e quem terminou o
 * checklist antes não o vê voltar. «Olá» é a porta de entrada, não uma pendência.
 */
export function pendenciasDaConfiguracao(s: StatusOnboarding | undefined, administra: boolean, checklistCompleto: boolean) {
  if (!s) return null;
  if (!s.acompanha && (!administra || checklistCompleto)) return null;
  const base = s.passos.filter((p) => p.contado && p.permitido && p.id !== "ola");
  const faltam = base.filter((p) => p.estado !== "feito");
  if (!faltam.length) return null;
  return { faltam, porcento: Math.round(((base.length - faltam.length) * 100) / base.length) }; // guarda-arred: % inteiro do anel
}

export function ContinueConfigurando({ faltam, porcento, onOcultar }: NonNullable<ReturnType<typeof pendenciasDaConfiguracao>> & { onOcultar: () => void }) {
  return (
    <div className="pn-cc" data-testid="pn-continuar">
      <AnelPorcento pct={porcento} className="pn-cc-anel" testid="pn-cc-pct" />
      <div className="pn-cc-tx">
        <h3 id="pn-cc-t">Continue configurando</h3>
        <p>{faltam.length === 1 ? "Falta 1 etapa" : `Faltam ${faltam.length} etapas`} para concluir a configuração do Nitrous.</p>
        <ul className="pn-cc-pend" aria-label="Configurações pendentes">
          {faltam.map((p) => {
            const d = destinoDoPasso(p.id);
            return <li key={p.id}><Link to={d.to as never} search={d.search as never} data-pendencia={p.id}>{p.titulo}</Link></li>;
          })}
        </ul>
      </div>
      <div className="pn-cc-acts">
        <Link to="/configurar" search={{ passo: "retomar" } as never} className="btn primary" data-testid="pn-cc-continuar">Continuar<ArrowRight className="ic" weight="bold" /></Link>
        <button type="button" className="btn ghost" onClick={onOcultar} data-testid="pn-cc-ocultar">Ocultar</button>
      </div>
    </div>
  );
}
