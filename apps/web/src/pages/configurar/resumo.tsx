import { ArrowRight, Check, Pause, Sparkle } from "@phosphor-icons/react";
import { useCan } from "../../lib/session";
import { Button } from "../../ui/ui";
import { DadosExemplo } from "./DadosExemplo";
import { ehTelaPasso, Corpo, Rodape, tituloDoPasso, type Ctx } from "./comum";
import type { PassoOnboarding } from "./useOnboarding";

const rotulo = (p: PassoOnboarding) => (p.estado === "feito" ? "Feito" : p.estado === "pulado" ? "Pulado" : "A fazer");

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
  const faltam = s.total - s.feitos;
  const pulados = s.passos.filter((p) => p.contado && p.permitido && p.estado === "pulado");
  const primeiro = ctx.me.nome.trim().split(/\s+/)[0] ?? "";
  return (
    <section className="cfg-scr" data-s="retomar">
      <Corpo icone={<Pause className="ic" />} titulo={`Bem-vindo de volta, ${primeiro}`}
        lead={<>Você parou em <b>{tituloDoPasso(s, s.onde_parou)}</b>. Faltam {faltam} {faltam === 1 ? "passo" : "passos"}.</>}>
        <Barra passos={s.passos} atual={s.onde_parou} />
        {pulados.length > 0 && (
          <ul className="cfg-stl" data-testid="cfg-pulados">
            {pulados.map((p) => (
              <li key={p.id}>
                <span className="stt"><b>{p.titulo}</b><small>Pulado</small></span>
                <button type="button" className="btn sm" onClick={() => ctx.ir(ehTelaPasso(p.id) ? p.id : "fim")}>Fazer agora</button>
              </li>
            ))}
          </ul>
        )}
      </Corpo>
      <Rodape ctx={ctx}>
        <button type="button" className="btn ghost xl" onClick={() => void ctx.sair("depois")} data-testid="cfg-agora-nao">Agora não</button>
        <span className="grow" />
        <Button type="button" className="primary xl" onClick={() => ctx.ir(ehTelaPasso(s.onde_parou) ? s.onde_parou : "fim")} data-testid="cfg-continuar">Continuar de onde parei<ArrowRight className="ic arr" weight="bold" /></Button>
      </Rodape>
    </section>
  );
}

/** Depois da tela 5: o que já foi feito e o que ficou. Os passos seguintes (dados, recebimento, notas, equipe…) entram nas fases ONB-02 e ONB-03. */
export function TelaFim({ ctx }: { ctx: Ctx }) {
  const can = useCan();
  const s = ctx.status;
  const lista = s.passos.filter((p) => ehTelaPasso(p.id));
  return (
    <section className="cfg-scr" data-s="fim">
      <Corpo icone={<Sparkle className="ic" />} titulo="O essencial está no lugar" lead="Sua empresa já tem CNPJ, ramo, lojas e marca. O que ficou para depois continua aqui, esperando você.">
        <Barra passos={s.passos} atual="" />
        <ul className="cfg-stl" data-testid="cfg-resumo">
          {lista.map((p) => (
            <li key={p.id} data-passo={p.id}>
              <span className="stt"><b>{p.titulo}</b></span>
              <span className={`cfg-tag ${p.estado === "feito" ? "ok" : p.estado === "pulado" ? "warn" : "mut"}`}>{p.estado === "feito" && <Check className="ic" weight="bold" />}{rotulo(p)}</span>
              {p.estado !== "feito" && <button type="button" className="btn sm" onClick={() => ctx.ir(ehTelaPasso(p.id) ? p.id : "fim")}>Fazer</button>}
            </li>
          ))}
        </ul>
        {can("config.dados_exemplo|config.empresa") && <DadosExemplo className="cfg-dex" />}
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} onClick={() => void ctx.sair("depois")} data-testid="cfg-inicio">Ir para o Início<ArrowRight className="ic arr" weight="bold" /></Button>
      </Rodape>
    </section>
  );
}
