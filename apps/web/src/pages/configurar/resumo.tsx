import { ArrowRight, Pause } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { Button } from "../../ui/ui";
import { destinoDoPasso, ehTelaPasso, Corpo, Rodape, tituloDoPasso, type Ctx } from "./comum";
import type { PassoOnboarding } from "./useOnboarding";

/** Barra dos passos (feito, pulado, atual, a fazer), na ordem do servidor. */
function Barra({ passos, atual }: { passos: PassoOnboarding[]; atual: string }) {
  const f = passos.filter((p) => p.contado && p.permitido);
  const feitos = f.filter((p) => p.estado === "feito").length, pulados = f.filter((p) => p.estado === "pulado").length;
  return (
    <div className="cfg-steps" role="img" aria-label={`${feitos} feitos, ${pulados} pulados, ${f.length - feitos - pulados} por fazer`}>
      {f.map((p) => <i key={p.id} className={p.id === atual ? "c" : p.estado === "feito" ? "d" : p.estado === "pulado" ? "s" : ""} />)}
    </div>
  );
}

/** Volta à configuração depois de um tempo (ou de outro aparelho): onde parou e o que falta. */
export function TelaRetomar({ ctx }: { ctx: Ctx }) {
  const s = ctx.status;
  const nav = useNavigate();
  const contados = ctx.passos.filter((p) => p.contado && p.permitido);
  const faltam = contados.filter((p) => p.estado !== "feito").length;
  const pulados = contados.filter((p) => p.estado === "pulado");
  const primeiro = ctx.me.nome.trim().split(/\s+/)[0] ?? "";
  return (
    <section className="cfg-scr" data-s="retomar">
      <Corpo icone={<Pause className="ic" />} titulo={`Bem-vindo de volta, ${primeiro}`}
        lead={<>Você parou em <b>{tituloDoPasso(s, ctx.ondeParou)}</b>. Faltam {faltam} {faltam === 1 ? "passo" : "passos"}.</>}>
        <Barra passos={ctx.passos} atual={ctx.ondeParou} />
        {pulados.length > 0 && (
          <ul className="cfg-stl" data-testid="cfg-pulados">
            {pulados.map((p) => (
              <li key={p.id}>
                <span className="stt"><b>{p.titulo}</b><small>Pulado</small></span>
                <button type="button" className="btn sm" onClick={() => void nav(destinoDoPasso(p.id) as never)}>Fazer agora</button>
              </li>
            ))}
          </ul>
        )}
      </Corpo>
      <Rodape ctx={ctx}>
        <button type="button" className="btn ghost xl" onClick={() => void ctx.sair("depois")} data-testid="cfg-agora-nao">Agora não</button>
        <span className="grow" />
        <Button type="button" className="primary xl" onClick={() => ctx.ir(ehTelaPasso(ctx.ondeParou) ? ctx.ondeParou : "pronto")} data-testid="cfg-continuar">Continuar de onde parei<ArrowRight className="ic arr" weight="bold" /></Button>
      </Rodape>
    </section>
  );
}
