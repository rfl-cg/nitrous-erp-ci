// YT-09: checklist de implantação. Passos por área, marcados sozinhos pelos dados que já existem (o servidor calcula e já
// filtra pelo que o grupo da pessoa pode fazer). Aparece no topo do Painel para todos até a pessoa ocultar; também é um
// widget do catálogo (o mesmo corpo), e «Adicionar widget» o traz de volta.
import { ArrowRight, Check, CheckCircle, DotsThreeVertical, EyeSlash, ListChecks } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { useOnboarding } from "../pages/configurar/useOnboarding";
import { usePreferenciaUI } from "../lib/preferencias-ui";
import { useCan } from "../lib/session";
import { ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Popover, useToast } from "../ui/ui";
import { painelApi } from "./api";
import { ContinueConfigurando, pendenciasDaConfiguracao } from "./ContinueConfigurando";
import type { DadosImplantacao, PassoImplantacao } from "./tipos";

const AREAS_ORDEM = ["Empresa", "Fiscal", "Financeiro", "Cadastros e vendas"];

/** Rota do passo como o roteador pede: caminho e, se houver, a query (?aba=plano). */
function Ir({ rota, rotulo, titulo, proximo }: { rota: string; rotulo: string; titulo: string; proximo: boolean }) {
  const [to, qs] = rota.split("?");
  return (
    <Link to={to as never} search={(qs ? Object.fromEntries(new URLSearchParams(qs)) : undefined) as never} className="pn-impl-go" aria-label={`${rotulo}: ${titulo}`} data-proximo={proximo || undefined}>
      {rotulo}<ArrowRight className="ic" weight="bold" />
    </Link>
  );
}

function Revisar({ id, titulo }: { id: string; titulo: string }) {
  const qc = useQueryClient();
  const m = useMutation({ mutationFn: () => painelApi.revisarPasso(id), onSuccess: () => qc.invalidateQueries({ queryKey: ["painel"] }) });
  return <button type="button" className="pn-impl-go" disabled={m.isPending} aria-label={`Marcar como revisado: ${titulo}`} onClick={() => m.mutate()}>Marcar como revisado</button>;
}

export function ImplantacaoCorpo({ dados, marcados }: { dados: DadosImplantacao; marcados?: ReadonlySet<string> }) {
  const { passos, feitos, total } = dados;
  const pct = total ? Math.round((feitos / total) * 100) : 0; // guarda-arred: % inteiro da barra de progresso
  const areas = AREAS_ORDEM.map((a) => ({ area: a, lista: passos.filter((p) => p.area === a) })).filter((g) => g.lista.length);
  let n = 0;
  let achouProximo = false;
  return (
    <div className="pn-impl-corpo">
      <div className="pn-impl-top">
        <div className="pn-impl-trilho" role="progressbar" aria-valuemin={0} aria-valuemax={total} aria-valuenow={feitos} aria-label="Etapas concluídas"><i style={{ transform: `scaleX(${total ? feitos / total : 0})` }} /></div>
        <span className="pn-impl-pct num">{pct}%</span>
      </div>
      <div className="pn-impl-areas">
        {areas.map((g) => (
          <div className="pn-impl-area" key={g.area}>
            <h4>{g.area}</h4>
            {g.lista.map((p: PassoImplantacao) => {
              const idx = ++n;
              const proximo = !p.feito && !achouProximo;
              if (proximo) achouProximo = true;
              return (
                <div key={p.id} className={`pn-impl-passo${p.feito ? " feito" : ""}${proximo ? " prox" : ""}${marcados?.has(p.id) ? " marcou" : ""}`} data-passo={p.id} data-feito={p.feito}>
                  <span className="nb" aria-hidden="true">{p.feito ? <Check className="ic" weight="bold" /> : idx}</span>
                  <b>{p.titulo}<span className="sr">{p.feito ? " (feito)" : " (a fazer)"}</span></b>
                  <small>{p.feito ? "Concluído" : p.criterio}</small>
                  {!p.feito && <div className="pn-impl-acoes"><Ir rota={p.rota} rotulo={proximo ? "Fazer agora" : "Abrir"} titulo={p.titulo} proximo={proximo} />{p.revisavel && <Revisar id={p.id} titulo={p.titulo} />}</div>}
                </div>
              );
            })}
          </div>
        ))}
      </div>
      <p className="pn-impl-nota">Cada etapa é marcada automaticamente quando o dado existe no sistema. São exibidas apenas as etapas que o seu grupo pode executar.</p>
    </div>
  );
}

const ESQUELETO = (
  <section className="pn-impl" aria-busy="true" aria-label="Implantação">
    <div className="pn-impl-h"><span className="pn-impl-wi pn-impl-sk" /><span className="pn-impl-sk" style={{ width: 180, height: 14 }} /></div>
    <div className="pn-impl-sk" style={{ width: "100%", height: 10, borderRadius: 999, marginBottom: 16 }} role="status" aria-label="Carregando" />
    <div className="pn-impl-areas">{[0, 1, 2, 3].map((i) => <div key={i} style={{ display: "grid", gap: 10 }}><span className="pn-impl-sk" style={{ width: "50%", height: 11 }} /><span className="pn-impl-sk" style={{ width: "90%", height: 30 }} /><span className="pn-impl-sk" style={{ width: "80%", height: 30 }} /></div>)}</div>
  </section>
);

/** O quadro do topo do Painel: carrega sozinho, marca os passos que acabaram de ficar prontos e pode ser ocultado (com «Desfazer»). */
export function ImplantacaoTopo() {
  const toast = useToast();
  const [pref, definir] = usePreferenciaUI("implantacao", { oculta: false });
  const oculta = !!pref.oculta;
  const can = useCan();
  // ONB-03: o que falta da configuração inicial entra no topo do mesmo quadro
  const onb = useOnboarding(!oculta, true);
  const q = useQuery({ queryKey: ["painel", "implantacao"], queryFn: () => painelApi.implantacao(), enabled: !oculta, staleTime: 0, refetchOnMount: "always", refetchOnWindowFocus: true });
  const dados = q.data;
  // passos que ficaram prontos enquanto a pessoa estava aqui (ou ao voltar para a aba): marca, anima e avisa
  const anterior = useRef<Set<string> | null>(null);
  const [marcados, setMarcados] = useState<ReadonlySet<string>>(new Set());
  useEffect(() => {
    if (!dados) return;
    const agora = new Set(dados.passos.filter((p) => p.feito).map((p) => p.id));
    const antes = anterior.current;
    anterior.current = agora;
    if (!antes) return;
    const novos = dados.passos.filter((p) => p.feito && !antes.has(p.id));
    if (!novos.length) return;
    setMarcados(new Set(novos.map((p) => p.id)));
    toast(`Etapa concluída: ${novos.map((p) => p.titulo).join(", ")}`);
  }, [dados]); // eslint-disable-line react-hooks/exhaustive-deps -- só reage ao dado novo

  const ocultar = () => {
    definir({ oculta: true });
    toast("Checklist ocultado. Para restaurar, use Personalizar › Adicionar widget.", "ok", { rotulo: "Desfazer", aoTocar: () => definir({ oculta: false }), duracaoMs: 60_000 });
  };

  if (oculta) return null;
  if (q.isPending || onb.isLoading) return ESQUELETO;
  // UX-32: a falha não esconde o checklist sem aviso
  if (estadoDaLista(q, false) === "erro") return <section className="pn-impl" aria-label="Implantação"><ErroCarregar q={q} compacto titulo="Não foi possível carregar a implantação" /></section>;
  if (!dados) return null;
  const pend = pendenciasDaConfiguracao(onb.data, can("config.empresa"), dados.completo);
  const topo = pend ? <ContinueConfigurando {...pend} onOcultar={ocultar} /> : null;
  // sem passo do checklist para o grupo da pessoa (convidado), sobra só o que falta configurar
  if (dados.total === 0) return topo && <section className="pn-impl" aria-labelledby="pn-cc-t" data-testid="pn-implantacao">{topo}</section>;
  // UX-32: o que falta configurar não some calado quando a consulta falha
  const falhaConfig = estadoDaLista(onb, false) === "erro" ? <ErroCarregar q={onb} compacto titulo="Não foi possível carregar as configurações pendentes" /> : null;
  if (dados.completo) {
    // passou pela configuração nova, concluiu e não falta nada: o quadro sai sozinho (§5)
    if (!pend && onb.data?.concluido) return null;
    return (
      <section className="pn-impl" aria-label="Implantação" data-testid="pn-implantacao" data-completo="true">
        {topo}
        {falhaConfig}
        <div className="pn-impl-ok">
          <span className="pn-impl-okb"><CheckCircle className="ic" weight="bold" /></span>
          <div className="pn-impl-oktx"><h3>Implantação concluída</h3><p>As {dados.total} etapas estão concluídas. Este quadro é removido do Painel e pode ser restaurado pelo catálogo de widgets.</p></div>
          <button type="button" className="btn" onClick={ocultar}>Remover do Painel</button>
        </div>
      </section>
    );
  }
  return (
    <section className="pn-impl" aria-labelledby="pn-impl-t" data-testid="pn-implantacao">
      {topo}
      {falhaConfig}
      <div className="pn-impl-h">
        <span className="pn-impl-wi" aria-hidden="true"><ListChecks className="ic" weight="bold" /></span>
        <h3 id="pn-impl-t">Implantação <small className="num">{dados.feitos} de {dados.total} passos</small></h3>
        <Popover align="right" trigger={({ toggle, ref }) => <button ref={ref} type="button" className="icon-btn" aria-label="Opções do checklist" onClick={toggle}><DotsThreeVertical className="ic" weight="bold" /></button>}>
          {(fechar) => <button type="button" className="it" onClick={() => { fechar(); ocultar(); }}><EyeSlash className="ic" />Ocultar do Painel</button>}
        </Popover>
      </div>
      <ImplantacaoCorpo dados={dados} marcados={marcados} />
    </section>
  );
}
