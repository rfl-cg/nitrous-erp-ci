// «Hoje» do vendedor no celular (CEL-03, desenho `docs/modulos/celular-erp/hoje.webp`): a data e as visitas feitas, a rota com a
// parada da vez em destaque, as pendências, a meta e o fechamento do dia. Os dados e as ações são os de `useDiaDoVendedor`, os mesmos
// do computador e do tablet (`Hoje.tsx`), que não baixam este pedaço.
import { ArrowsClockwise, Briefcase, CalendarCheck, CaretDown, Check, CheckCircle, ClipboardText, MapPin, NavigationArrow, Phone, PhoneCall, Truck, WarningCircle, WifiSlash } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useContext, useState } from "react";
import { capitalizar, fmtDiaSemanaMes } from "../../lib/datas";
import { podeEntregar, PERM_CAMPO } from "../../shell/modo-campo";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { Linha } from "../../ui/celular/Linha";
import { Secao } from "../../ui/celular/Secao";
import { Empty, Spinner } from "../../ui/ui";
import { alvoDaParada } from "./checkin-fluxo";
import { useRascunhos } from "./guardados";
import { useCargasAbertas } from "./hoje-cargas";
import { useDiaDoVendedor } from "./hoje-dia";
import { fechoDaFila, paradaFeita, rascunhosAbertos, textoPrazo, type ItemDia } from "./hoje-regras";
import { FaltaNoHoje } from "./meta-falta";
import { linkNavegar, telefoneLink, type ParadaVista } from "./rota-local";
import { AbrirFilaDoCampo, useContagemFila } from "./Sincronia";
import "./hoje-celular.css";

/** A parada da vez abre com as três ações; as demais, compactas, mantêm o registro da chegada em um toque (ligar está na ficha, navegar no mapa). */
function Parada({ p, n, atual, onCheckin, onVer }: { p: ParadaVista; n: number; atual: boolean; onCheckin: () => void; onVer: () => void }) {
  const andamento = !!p.visita_id && !!p.em_andamento;
  const feita = paradaFeita(p);
  const contestada = p.visita_status === "contestada";
  const chegada = (classe: string, comTexto: boolean) =>
    andamento ? (
      <Link to="/campo/rota" className={classe} data-testid="hoje-parada-abrir" aria-label={`Continuar a visita de ${p.nome}`}>{comTexto ? "Continuar visita" : <MapPin aria-hidden="true" weight="fill" />}</Link>
    ) : (
      <button type="button" className={classe} onClick={onCheckin} data-testid="hoje-parada-abrir" aria-label={`Registrar chegada em ${p.nome}`}><MapPin aria-hidden="true" />{comTexto && "Registrar chegada"}</button>
    );
  return (
    <li className={`hc-parada ${atual ? "agora" : ""}`} data-testid="hoje-parada" data-feita={feita ? "1" : "0"} data-atual={atual ? "1" : "0"}>
      <div className="hc-p-linha">
        <button type="button" className="hj-nome hc-nome" onClick={onVer} data-testid="hoje-parada-ficha">
          <span className={`hc-n ${feita ? "feita" : ""}`} aria-hidden="true">{feita ? <Check weight="bold" /> : n}</span>
          <span className="hc-tx">
            <b>{p.nome}</b>
            <small>{[p.endereco, p.bairro].filter(Boolean).join(" · ") || "Sem endereço"}</small>
            {feita && <small className={contestada ? "aviso" : "ok"}>{contestada ? "Contestada" : "Visitado"}{p.naFila || p.checkoutNaFila ? " · na fila" : ""}</small>}
            {andamento && <small className="aviso">Em andamento</small>}
            {p.atrasada && !feita && <small className="perigo">Atrasada {p.atraso_dias} {p.atraso_dias === 1 ? "dia" : "dias"}</small>}
            {p.alertas_crm > 0 && !feita && <small className="aviso">{p.alertas_crm} {p.alertas_crm === 1 ? "alerta do CRM" : "alertas do CRM"}</small>}
          </span>
          <span className="sr-only">Ver a ficha do cliente</span>
        </button>
        {!atual && !feita && chegada("btn hj-bt hc-ico", false)}
      </div>
      {atual && !feita && (
        <div className="hj-acts hc-acts">
          {chegada("btn primary hc-chegada", true)}
          {p.lat != null && p.lng != null && !andamento && <a className="btn hc-ico" href={linkNavegar({ lat: p.lat, lng: p.lng, nome: p.nome })} aria-label={`Navegar até ${p.nome}`}><NavigationArrow aria-hidden="true" /></a>}
          {p.telefone && !andamento && <a className="btn hc-ico" href={telefoneLink(p.telefone)} aria-label={`Ligar para ${p.nome}`}><Phone aria-hidden="true" /></a>}
        </div>
      )}
    </li>
  );
}

/** Um retorno ou uma tarefa: o que é, de quem, o prazo e «Concluir» (a oportunidade abre em Oportunidades). */
function Item({ it, hoje, tipo, onConcluir }: { it: ItemDia; hoje: string; tipo: "retorno" | "tarefa"; onConcluir?: (i: ItemDia) => void }) {
  const op = it.oport;
  const ag = it.item;
  const titulo = op ? op.titulo : ag!.titulo;
  const sub = op ? [op.cliente, op.proxima_acao || "Próxima ação"].filter(Boolean).join(" · ") : [ag!.pessoa_nome, ag!.descricao].filter(Boolean).join(" · ");
  const pode = !!ag && !!onConcluir && (!ag.somente_leitura || ag.pode_concluir);
  return (
    <li className="hc-item" data-testid={`hoje-${tipo}`} data-origem={it.origem}>
      <span className="hc-ic" aria-hidden="true">{op ? <Briefcase /> : tipo === "retorno" ? <PhoneCall /> : <CalendarCheck />}</span>
      <span className="hc-tx">
        <b>{titulo}</b>
        {sub && <small>{sub}</small>}
        <small className={it.atraso > 0 ? "perigo" : ""}>{textoPrazo(it.dia, hoje)}{op ? " · Oportunidade" : ""}</small>
      </span>
      {op && <Link to="/campo/oportunidades" className="btn hj-bt" data-testid="hoje-abrir-oport" aria-label={`Abrir oportunidades: ${titulo}`}>Abrir</Link>}
      {pode && <button type="button" className="btn hj-bt" onClick={() => onConcluir!(it)} data-testid="hoje-concluir" aria-label={`Concluir ${tipo === "retorno" ? "o retorno" : "a tarefa"}: ${titulo}`}>Concluir</button>}
    </li>
  );
}

export default function HojeCelular() {
  const nav = useNavigate();
  const { me, can, rede, e, hoje, podeRota, podeAgenda, semAcesso, rota, agenda, oport, metas, checkin, paradas, tarefas, retornos, resumo, atual, feitas, carregando, semNada, atualizando, concluir, atualizar } = useDiaDoVendedor();
  const { abrirCheckin, abrirFicha, folhas } = checkin;
  const [verFeitas, setVerFeitas] = useState(false);
  const { rascunhos } = useRascunhos();
  const fila = fechoDaFila(useContagemFila(e).itens);
  const abrirFila = useContext(AbrirFilaDoCampo);
  const cargas = useCargasAbertas(me && podeEntregar(me) ? e : undefined);

  if (semAcesso) {
    return <div className="cp-pg"><Empty icon={<CalendarCheck className="ic lg" />} title="Sem acesso ao Hoje" text="Solicite ao administrador a liberação de «Fazer a própria rota de visitas» ou «Ver a agenda» no seu grupo de acesso." /></div>;
  }

  const cartaoDe = (p: ParadaVista) => <Parada key={p.id} p={p} n={paradas.indexOf(p) + 1} atual={p === atual} onCheckin={() => abrirCheckin(alvoDaParada(p, rota.hoje!))} onVer={() => abrirFicha({ cliente_id: p.cliente_id, nome: p.nome, parada: p })} />;
  const onConcluir = can("agenda.editar") ? (x: ItemDia) => void concluir(x) : undefined;
  const veRetornos = (podeAgenda || podeRota) && !(agenda.isLoading && oport.isLoading);
  const veTarefas = podeAgenda && !agenda.isLoading;
  // os já enviados não entram; os que estão na fila contam em «aguardando conexão»
  const abertos = can(PERM_CAMPO) ? rascunhosAbertos(rascunhos) : [];
  const aCorrigir = abertos.filter((r) => r.estado === "precisa_revisao").length;
  // «—» é «não carregado»: zero só quando a leitura chegou e não há nada
  const numero = (sem: unknown, n: number) => (carregando || sem ? "—" : n);
  const semRetornos = agenda.falha || oport.falha;
  const ir = (to: "/campo/rascunhos" | "/campo/entregas") => () => void nav({ to });
  const icone = (I: typeof Truck) => <span className="hc-ic" aria-hidden="true"><I /></span>;

  return (
    <div className="cp-pg cel hc-pg" data-testid="campo-hoje">
      <div className="hc-alto">
        <div className="hc-data">
          <h2 data-testid="hoje-data">{capitalizar(fmtDiaSemanaMes(`${hoje}T12:00:00`, "long"))}</h2>
          {podeRota && paradas.length > 0 && <p data-testid="hoje-progresso">{resumo.visitasFeitas} de {resumo.visitasTotal} {resumo.visitasTotal === 1 ? "visita concluída" : "visitas concluídas"}</p>}
        </div>
        <button type="button" className={`cel-topo-bt rt-atualizar ${atualizando ? "gira" : ""}`} aria-label="Atualizar o dia" onClick={atualizar} data-testid="hoje-atualizar">
          {rede.online ? <ArrowsClockwise aria-hidden="true" /> : <WifiSlash aria-hidden="true" />}
        </button>
      </div>
      {!rede.online && <p className="hc-aviso" role="status" data-testid="hoje-offline"><WifiSlash aria-hidden="true" /> Sem conexão. Exibindo os dados salvos neste aparelho; as conclusões são enviadas automaticamente após a reconexão.</p>}

      {carregando && <div className="cp-centro"><Spinner /></div>}
      {semNada && !rota.falha && !agenda.falha && !oport.falha && <Empty icon={<CheckCircle className="ic lg" />} title="Nenhuma visita hoje" text="Não há visita, retorno ou tarefa para hoje. Use «Minha rota» para incluir um cliente ou abra o catálogo." action={<Link to="/campo/rota" className="btn">Abrir Minha rota</Link>} />}

      {podeRota && !rota.isLoading && (
        <Secao titulo="Rota do dia" acao={{ rotulo: "Ver no mapa", aoTocar: () => void nav({ to: "/campo/rota" }) }}>
          {rota.falha === "erro" ? <ErroCarregar q={{ error: rota.error, refetch: rota.refetch }} oque="a rota" /> : rota.falha === "sem-sinal" ? (
            <Empty icon={<WifiSlash className="ic lg" />} title="Rota ainda não baixada" text="Abra a rota uma vez com conexão: ela fica salva neste aparelho durante o dia." action={<button type="button" className="btn" onClick={() => void rota.refetch()}>Tentar novamente</button>} />
          ) : paradas.length === 0 ? (
            <p className="hc-vazio" data-testid="hoje-rota-vazia">Nenhuma visita marcada para hoje.</p>
          ) : (
            <>
              {feitas > 0 && (
                <button type="button" className="hj-feitas hc-feitas" aria-expanded={verFeitas} aria-controls="hj-feitas-lista" onClick={() => setVerFeitas((v) => !v)} data-testid="hoje-feitas">
                  <span className="hc-n feita" aria-hidden="true"><Check weight="bold" /></span>
                  <b>{feitas} {feitas === 1 ? "visita feita" : "visitas feitas"}</b>
                  <span className="hc-ver">{verFeitas ? "Ocultar" : "Ver"}<CaretDown aria-hidden="true" /></span>
                </button>
              )}
              {feitas > 0 && <ul id="hj-feitas-lista" className="cel-cartao" hidden={!verFeitas} data-testid="hoje-paradas-feitas">{paradas.filter(paradaFeita).map(cartaoDe)}</ul>}
              {feitas === paradas.length ? <p className="hc-vazio">Todas as visitas concluídas.</p> : <ul className="cel-cartao" data-testid="hoje-paradas">{paradas.filter((p) => !paradaFeita(p)).map(cartaoDe)}</ul>}
            </>
          )}
        </Secao>
      )}

      {(veRetornos || veTarefas || cargas > 0) && (
        <Secao titulo="Pendências">
          {resumo.atrasados > 0 && <p className="hc-aviso atraso" role="status" data-testid="hoje-atrasados"><CalendarCheck aria-hidden="true" /><span><b>{resumo.atrasados} {resumo.atrasados === 1 ? "item atrasado" : "itens atrasados"}</b> de dias anteriores. Conclua para removê-los da lista.</span></p>}
          {agenda.falha === "erro" && <ErroCarregar q={{ error: agenda.error, refetch: agenda.refetch }} oque="a agenda" compacto />}
          {oport.falha === "erro" && <ErroCarregar q={{ error: oport.error, refetch: oport.refetch }} oque="as oportunidades" compacto />}
          <ul className="cel-cartao" data-testid="hoje-pendencias">
            {veRetornos && agenda.falha !== "erro" && oport.falha !== "erro" && (retornos.length === 0 ? (
              <li className="hc-nada" data-testid="hoje-retornos-vazio">{agenda.falha === "sem-sinal" || oport.falha === "sem-sinal" ? "Retornos ainda não baixados neste aparelho. Abra «Hoje» uma vez com conexão." : "Nenhum retorno para hoje."}</li>
            ) : retornos.map((it) => <Item key={it.chave} it={it} hoje={hoje} tipo="retorno" onConcluir={onConcluir} />))}
            {veTarefas && agenda.falha !== "erro" && (tarefas.length === 0 ? (
              <li className="hc-nada" data-testid="hoje-tarefas-vazio">{agenda.falha === "sem-sinal" ? "Tarefas ainda não baixadas neste aparelho. Abra «Hoje» uma vez com conexão." : "Nenhuma tarefa em aberto."}</li>
            ) : tarefas.map((it) => <Item key={it.chave} it={it} hoje={hoje} tipo="tarefa" onConcluir={onConcluir} />))}
            {cargas > 0 && <Linha testid="hoje-entregas" inicio={icone(Truck)} titulo={cargas === 1 ? "1 carga de entrega em aberto" : `${cargas} cargas de entrega em aberto`} seta aoTocar={ir("/campo/entregas")} />}
          </ul>
        </Secao>
      )}

      <FaltaNoHoje r={metas.data} />

      <Secao titulo="Fechamento do dia" resumo="Neste aparelho">
        <div className="hj-resumo" role="group" aria-label="Resumo do dia" data-testid="hoje-resumo">
          {podeRota && <div className="hj-tile" data-testid="hoje-tile-visitas"><span className="hj-v num">{numero(rota.falha, resumo.visitasFeitas)}{!carregando && !rota.falha && <small>/{resumo.visitasTotal}</small>}</span><span className="hj-k">Visitas feitas</span></div>}
          <div className="hj-tile" data-testid="hoje-tile-retornos"><span className="hj-v num">{numero(semRetornos, resumo.retornos)}</span><span className="hj-k">Retornos em aberto</span></div>
          {podeAgenda && <div className="hj-tile" data-testid="hoje-tile-tarefas"><span className="hj-v num">{numero(agenda.falha, resumo.tarefas)}</span><span className="hj-k">Tarefas em aberto</span></div>}
        </div>
        {(abertos.length > 0 || Object.values(fila).some((n) => n > 0)) && (
          <ul className="cel-cartao">
            {abertos.length > 0 && <Linha testid="hoje-rascunhos" inicio={icone(ClipboardText)} titulo="Pedidos em aberto" secundaria={aCorrigir ? `${aCorrigir} para corrigir` : undefined} valor={String(abertos.length)} seta aoTocar={ir("/campo/rascunhos")} />}
            {fila.pedidos > 0 && <Linha testid="hoje-na-fila" inicio={icone(WifiSlash)} titulo="Pedidos aguardando conexão" valor={String(fila.pedidos)} seta aoTocar={ir("/campo/rascunhos")} />}
            {fila.visitas > 0 && <Linha testid="hoje-visitas-na-fila" inicio={icone(WifiSlash)} titulo="Visitas aguardando conexão" valor={String(fila.visitas)} seta aoTocar={abrirFila} />}
            {fila.conclusoes > 0 && <Linha testid="hoje-agenda-na-fila" inicio={icone(WifiSlash)} titulo="Conclusões aguardando conexão" valor={String(fila.conclusoes)} seta aoTocar={abrirFila} />}
            {fila.outros > 0 && <Linha testid="hoje-outros-na-fila" inicio={icone(WifiSlash)} titulo="Outros registros aguardando conexão" valor={String(fila.outros)} seta aoTocar={abrirFila} />}
            {fila.recusados > 0 && <Linha testid="hoje-recusados" inicio={icone(WarningCircle)} titulo="Registros recusados pelo sistema" valor={String(fila.recusados)} seta aoTocar={abrirFila} />}
          </ul>
        )}
      </Secao>
      {folhas}
    </div>
  );
}
