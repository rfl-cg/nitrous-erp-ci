// VU-16: o grupo «Meu dia» da folha «Mais»: o que se usa todo dia, com um resumo em cada botão. Só lê o que «Hoje», a rota e as metas já
// leem (e guardam no aparelho), então vale sem sinal. Os mesmos links e `data-testid` de sempre.
import { Briefcase, CalendarCheck, Path as RouteIcon, Trophy, type Icon } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { hojeISO } from "../../lib/datas";
import { escopoDe } from "../../lib/offline/armazem";
import { useCan, useMe } from "../../lib/session";
import { useAgendaCampo, useConclusoesNaFila, useOportunidadesCampo } from "./hoje-local";
import { abertosDaAgenda, oportunidadesDevidas, retornosDoDia } from "./hoje-regras";
import { textoFalta, useMetasCampo } from "./meta-falta";
import { faltaDaMeta } from "./meta-regras";
import { useRotaCampo } from "./rota-local";

const qtd = (n: number, um: string, varios: string) => `${n} ${n === 1 ? um : varios}`;

function Cartao({ to, testid, Icone, titulo, sub }: { to: "/campo/hoje" | "/campo/rota" | "/campo/metas" | "/campo/oportunidades"; testid: string; Icone: Icon; titulo: string; sub: string }) {
  return (
    <Link to={to} className="cp-mais-dia" data-testid={testid}>
      <Icone className="ic" aria-hidden="true" />
      <b>{titulo}</b>
      {sub && <small>{sub}</small>}
    </Link>
  );
}

export default function MaisMeuDia() {
  const { data: me } = useMe();
  const can = useCan();
  const e = me ? escopoDe(me) : undefined;
  const hoje = hojeISO();
  const podeRota = can("rotas.visitar");
  const podeAgenda = can("agenda.ver");
  const rota = useRotaCampo(podeRota ? e : undefined);
  const agenda = useAgendaCampo(e, podeAgenda);
  const oport = useOportunidadesCampo(e, me?.funcionario_id ?? undefined, podeRota && !!me?.funcionario_id);
  const naFila = useConclusoesNaFila(e);
  // erro-silencioso: só o resumo do botão «Metas»; sem ele o botão leva à tela, que mostra o erro da leitura
  const metas = useMetasCampo(e, podeRota && !!me?.funcionario_id);

  const devidas = oportunidadesDevidas(oport.itens, hoje);
  const retornos = retornosDoDia(abertosDaAgenda(agenda.itens, "retorno", hoje, naFila), devidas).length;
  const tarefas = abertosDaAgenda(agenda.itens, "tarefa", hoje, naFila).length;
  const visitas = rota.hoje?.paradas.length ?? 0;
  const lendo = (podeRota && rota.isLoading) || (podeAgenda && agenda.isLoading);
  const resumoHoje = lendo ? "" : podeRota ? `${qtd(visitas, "visita", "visitas")}, ${qtd(retornos, "retorno", "retornos")}` : `${qtd(retornos, "retorno", "retornos")}, ${qtd(tarefas, "tarefa", "tarefas")}`;
  const vencidas = devidas.filter((i) => i.atraso > 0).length;
  const falta = faltaDaMeta(metas.data, hoje);

  return (
    <nav className="cp-mais-grade" aria-label="Meu dia">
      <Cartao to="/campo/hoje" testid="campo-hoje-link" Icone={CalendarCheck} titulo="Hoje" sub={resumoHoje} />
      {podeRota && <Cartao to="/campo/rota" testid="campo-minha-rota" Icone={RouteIcon} titulo="Minha rota" sub="Mapa e ordem" />}
      {podeRota && <Cartao to="/campo/metas" testid="campo-metas-link" Icone={Trophy} titulo="Metas e ranking" sub={falta ? textoFalta(falta) : "Posição da equipe"} />}
      {podeRota && <Cartao to="/campo/oportunidades" testid="campo-oportunidades-link" Icone={Briefcase} titulo="Oportunidades" sub={vencidas > 0 ? qtd(vencidas, "vencida", "vencidas") : "Próximas ações"} />}
    </nav>
  );
}
