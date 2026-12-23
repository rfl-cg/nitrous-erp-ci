import { ArrowRight, Check, Clock } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useCan } from "../../lib/session";
import { Button } from "../../ui/ui";
import { destinoDoPasso, PedirAdmin, Rodape, type Ctx } from "./comum";
import { DadosExemplo } from "./DadosExemplo";
import type { PassoOnboarding } from "./useOnboarding";
import "./finais.css";

const primeiroNome = (nome: string) => nome.trim().split(/\s+/)[0] ?? "";

/** 14 · Tudo pronto: o que ficou configurado e o que ficou para depois, cada um com o seu «Fazer». */
export function TelaPronto({ ctx }: { ctx: Ctx }) {
  const can = useCan();
  const nav = useNavigate();
  const passos = ctx.status.passos.filter((p) => p.contado);
  const feitos = passos.filter((p) => p.estado === "feito");
  const depois = passos.filter((p) => p.estado !== "feito");
  const item = (p: PassoOnboarding) => (
    <li key={p.id} data-passo={p.id}>
      {p.estado === "feito" ? <Check className="ic" weight="bold" /> : <Clock className="ic" />}
      <span>{p.titulo}</span>
      <span className="sr">{p.estado === "feito" ? "Feito" : p.estado === "pulado" ? "Pulado" : "A fazer"}</span>
      {p.estado !== "feito" && (p.permitido
        ? <button type="button" className="btn sm" onClick={() => void nav(destinoDoPasso(p.id) as never)}>Fazer</button>
        : <PedirAdmin />)}
    </li>
  );

  return (
    <section className="cfg-scr" data-s="pronto">
      <div className="cfg-body">
        <div className="cfg-hero">
          <div className="cfg-ring" aria-hidden="true"><span><Check className="ic" weight="bold" /></span></div>
          <h1 tabIndex={-1} data-cfg-titulo>Tudo pronto, {primeiroNome(ctx.me.nome)}!</h1>
          <p className="cfg-lead">{ctx.pessoal
            ? "Seu acesso está pronto."
            : depois.length ? "O que ficou para depois está no Início, em «Continue configurando»." : "O Nitrous está do jeito da sua empresa."}</p>
        </div>
        {!ctx.pessoal && (
          <div className="cfg-sum" data-testid="cfg-resumo">
            <div className="okl"><h3><Check className="ic" weight="bold" />Configurado</h3><ul data-testid="cfg-sum-ok">{feitos.map(item)}</ul></div>
            {depois.length > 0 && <div className="pdl"><h3><Clock className="ic" />Para depois</h3><ul data-testid="cfg-sum-depois">{depois.map(item)}</ul></div>}
          </div>
        )}
        {!ctx.pessoal && can("config.dados_exemplo|config.empresa") && <DadosExemplo className="cfg-dex" />}
      </div>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} onClick={() => void ctx.sair("concluir")} data-testid="cfg-inicio">{ctx.pessoal ? "Ir para o Início" : "Começar a vender"}<ArrowRight className="ic arr" weight="bold" /></Button>
      </Rodape>
    </section>
  );
}
