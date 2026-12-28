import { ArrowLeft, Camera, Check, Info, Trash, WifiSlash } from "@phosphor-icons/react";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { fmtHora } from "../../lib/datas";
import { escopoDe, type Escopo } from "../../lib/offline/armazem";
import { useRede } from "../../lib/offline/rede";
import { useMe } from "../../lib/session";
import { Empty, Spinner, useToast } from "../../ui/ui";
import { apagarRascunho, contas, enfileirarExecucao, faltando, fotoParaFila, gravarRascunho, lerRascunho, MAX_FOTOS, novaFoto, novoRascunho, type Campanha, type ItemExec, type RascunhoExec, type RespostaLocal } from "./exec-local";
import { useRotaCampo } from "./rota-local";
import "./crm-campo.css";
import "./crm-campo-f3.css";

const PRESENCA = [["presente", "Presente"], ["ausente", "Ausente"]] as const;

function Pergunta({ i, r, onMudar }: { i: ItemExec; r: RespostaLocal | undefined; onMudar: (x: RespostaLocal) => void }) {
  const lb = <span className="lb">{i.texto}{i.obrigatorio && <em> obrigatório</em>}</span>;
  if (i.tipo === "presenca") {
    return (
      <div className="ex-chk" data-testid="ex-item" data-tipo="presenca">
        <span className="tx">{i.texto}{i.obrigatorio && <em> obrigatório</em>}</span>
        <div className="ex-seg" role="group" aria-label={i.texto}>
          {PRESENCA.map(([v, rot]) => <button type="button" key={v} aria-pressed={r?.presenca === v} data-v={v} onClick={() => onMudar({ presenca: r?.presenca === v ? undefined : v })}>{rot}</button>)}
        </div>
      </div>
    );
  }
  if (i.tipo === "preco" || i.tipo === "numero") {
    return (
      <label className="field ex-campo" data-testid="ex-item" data-tipo={i.tipo}>
        {lb}
        <span className="ex-num">{i.tipo === "preco" && <span>R$</span>}<input className="in" inputMode="decimal" placeholder={i.tipo === "preco" ? "0,00" : "0"} value={r?.valor_num ?? ""} onChange={(e) => onMudar({ valor_num: e.target.value.replace(/[^\d.,]/g, "").slice(0, 12) })} aria-label={i.texto} /></span>
      </label>
    );
  }
  const opcoes = i.tipo === "sim_nao" ? [["sim", "Sim"], ["nao", "Não"]] : i.opcoes.map((o) => [o, o]);
  return (
    <div className="field ex-campo" data-testid="ex-item" data-tipo={i.tipo}>
      {lb}
      <div className="ex-seg" role="group" aria-label={i.texto}>
        {opcoes.map(([v, rot]) => <button type="button" key={v} aria-pressed={r?.valor_texto === v} onClick={() => onMudar({ valor_texto: r?.valor_texto === v ? undefined : v })}>{rot}</button>)}
      </div>
    </div>
  );
}

/**
 * Execução no ponto de venda (Modo vendedor, CRM de campo fase 3): fotos da gôndola, checklist de presença e pesquisa rápida do cliente.
 * Funciona sem sinal: a campanha vem da rota baixada de manhã, o rascunho fica no aparelho e tudo sobe pela fila quando o sinal volta.
 */
export function CampoExecucao() {
  const { clienteId } = useParams({ strict: false }) as { clienteId: string };
  const busca = new URLSearchParams(window.location.search);
  const visita = busca.get("visita") ?? undefined;
  const nomeUrl = busca.get("nome") ?? "";
  const { data: me } = useMe();
  const e = me ? escopoDe(me) : undefined;
  const nav = useNavigate();
  const toast = useToast();
  const rede = useRede();
  const { rota, isLoading } = useRotaCampo(e);
  const camps: Campanha[] = rota?.execucao ?? [];
  const [campId, setCampId] = useState("");
  const camp = camps.find((c) => c.id === campId) ?? camps[0];
  const [r, setR] = useState<RascunhoExec | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const foto = useRef<HTMLInputElement>(null);
  const nome = r?.cliente_nome || nomeUrl || rota?.clientes_360.find((c) => c.cliente_id === clienteId)?.nome || "Cliente";

  // de quem é o rascunho aberto: ele é gravado para o mesmo dono (`e` é um objeto novo a cada desenho da tela)
  const dono = useRef<Escopo | null>(null);

  // abre o rascunho do aparelho (se houver) ou começa um novo para a campanha escolhida
  useEffect(() => {
    if (!e || !camp) return;
    let vivo = true;
    void lerRascunho(e, clienteId, camp.id).then((x) => {
      if (!vivo) return;
      dono.current = e;
      setR(x ?? novoRascunho(camp.id, { id: clienteId, nome }, visita));
    });
    return () => { vivo = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só ao trocar de pessoa, loja, campanha ou cliente
  }, [e?.user_id, e?.loja_id, camp?.id, clienteId]);
  // guarda a cada mudança do rascunho: sair da tela ou perder o sinal não perde o que foi preenchido
  useEffect(() => {
    if (dono.current && r) void gravarRascunho(dono.current, r);
  }, [r]);

  if (isLoading && !rota) return <div className="cp-pg"><div className="cp-centro"><Spinner /></div></div>;
  if (!camp || !r) {
    return (
      <div className="cp-pg">
        <Empty icon={<Info className="ic lg" />} title={rota ? "Nenhuma campanha de execução vigente" : "Rota ainda não baixada"} text={rota ? "O supervisor ainda não elaborou o checklist e a pesquisa para esta visita (Vendas › CRM de campo › Execução no ponto de venda do cliente)." : "Abra a rota uma vez com conexão: a campanha fica salva neste aparelho."} action={<Link className="btn" to="/campo/rota">Voltar para a rota</Link>} />
      </div>
    );
  }
  const c = contas(camp, r);
  const falta = faltando(camp, r);
  const itensPres = camp.itens.filter((i) => i.tipo === "presenca");
  const perguntas = camp.itens.filter((i) => i.tipo !== "presenca");
  const muda = (id: string, x: RespostaLocal) => setR((a) => (a ? { ...a, respostas: { ...a.respostas, [id]: x } } : a));
  const tirar = async (f: File | undefined) => {
    if (!f || r.fotos.length >= MAX_FOTOS) return;
    try {
      const url = await fotoParaFila(f);
      if (!url) return toast("Não foi possível reduzir esta foto para o tamanho permitido (600 KB). Tire a foto novamente, um pouco mais de longe.", "erro");
      setR((a) => (a ? { ...a, fotos: [...a.fotos, novaFoto(url)] } : a));
    } catch {
      toast("Não foi possível ler a foto.", "erro");
    }
  };
  const salvar = async (status: "rascunho" | "concluida") => {
    if (!e || ocupado) return;
    setOcupado(true);
    try {
      const novo = await enfileirarExecucao(e, camp, r, status, nome);
      if (status === "rascunho") setR(novo);
      toast(status === "concluida" ? (rede.online ? "Execução concluída" : "Execução concluída · será enviada após a reconexão") : "Rascunho salvo");
      if (status === "concluida") void nav({ to: "/campo/rota" });
    } catch {
      toast("Não foi possível salvar neste aparelho.", "erro");
    } finally {
      setOcupado(false);
    }
  };
  const descartar = async () => {
    if (!e) return;
    await apagarRascunho(e, r);
    setR(novoRascunho(camp.id, { id: clienteId, nome }, visita));
  };
  return (
    <div className="cp-pg ex-pg" data-testid="campo-execucao">
      <div className="ex-topo">
        <Link to="/campo/rota" className="cp-ib" aria-label="Voltar para a rota"><ArrowLeft className="ic" /></Link>
        <div><b>{nome}</b><small>{visita ? "visita em andamento" : "execução no ponto de venda"}</small></div>
      </div>
      {!rede.online && <p className="cp-nota rt-off"><WifiSlash className="ic" /> Sem conexão. O preenchimento fica salvo neste aparelho e é enviado automaticamente após a reconexão.</p>}
      {camps.length > 1 && (
        <div className="ex-seg" role="group" aria-label="Campanha">
          {camps.map((x) => <button type="button" key={x.id} aria-pressed={x.id === camp.id} onClick={() => setCampId(x.id)}>{x.nome}</button>)}
        </div>
      )}
      <div className="cp-lab"><span>Fotos da gôndola</span><span className="crm-dica num">{r.fotos.length} de {MAX_FOTOS}</span></div>
      <div className="ex-fotos" data-testid="ex-fotos">
        {r.fotos.map((f) => (
          <div className="ex-foto" key={f.id} data-testid="ex-foto">
            <img src={f.dataUrl} alt="Foto da gôndola" decoding="async" />
            <span className="tag">{fmtHora(f.tirada_em)}{f.naFila ? " · na fila" : ""}</span>
            {!f.naFila && <button type="button" className="rm" aria-label="Remover foto" onClick={() => setR((a) => (a ? { ...a, fotos: a.fotos.filter((x) => x.id !== f.id) } : a))}><Trash className="ic" /></button>}
          </div>
        ))}
      </div>
      <input ref={foto} type="file" accept="image/*" capture="environment" hidden onChange={(ev) => { void tirar(ev.target.files?.[0]); ev.target.value = ""; }} data-testid="ex-foto-input" />
      <button type="button" className="addv" disabled={r.fotos.length >= MAX_FOTOS} onClick={() => foto.current?.click()} data-testid="ex-tirar-foto"><Camera className="ic" />{r.fotos.length ? "Tirar outra foto" : "Tirar foto da gôndola"}</button>
      <p className="crm-dica ex-lgpd"><Info className="ic" /> Fotografe só produtos e prateleiras. Não inclua pessoas (clientes, funcionários) nem documentos.</p>
      {itensPres.length > 0 && (
        <div className="cp-card" data-testid="ex-checklist">
          <div className="cp-lab" style={{ margin: 0 }}><span>Checklist de presença</span><span className="crm-dica num">{c.respondidos} de {c.total}</span></div>
          {itensPres.map((i) => <Pergunta key={i.id} i={i} r={r.respostas[i.id]} onMudar={(x) => muda(i.id, x)} />)}
          {c.ausentes > 0 && <p className="ex-rup" role="status" data-testid="ex-ruptura">{c.ausentes} {c.ausentes === 1 ? "item ausente" : "itens ausentes"}: é exibido no painel do supervisor como ruptura.</p>}
        </div>
      )}
      {perguntas.length > 0 && (
        <div className="cp-card" data-testid="ex-pesquisa">
          <div className="cp-lab" style={{ margin: 0 }}><span>Pesquisa rápida</span><span className="crm-dica">{perguntas.length} {perguntas.length === 1 ? "pergunta" : "perguntas"}</span></div>
          {perguntas.map((i) => <Pergunta key={i.id} i={i} r={r.respostas[i.id]} onMudar={(x) => muda(i.id, x)} />)}
        </div>
      )}
      <label className="field"><span className="lb">Observação</span><textarea className="in" rows={2} maxLength={500} value={r.nota} onChange={(ev) => setR({ ...r, nota: ev.target.value })} placeholder="Informação para o supervisor" /></label>
      <div className="cp-ctas ex-ctas">
        {falta.length > 0 && <p className="crm-dica" role="status">Respostas pendentes: {falta.map((i) => i.texto).join(", ")}{/[.?!]$/.test(falta[falta.length - 1]!.texto) ? "" : "."}</p>}
        <div className="row">
          <button type="button" className="btn cp-big" onClick={() => void salvar("rascunho")} disabled={ocupado} data-testid="ex-rascunho">Salvar rascunho</button>
          <button type="button" className="btn cp-big primary" style={{ flex: 1.5 }} onClick={() => void salvar("concluida")} disabled={ocupado || falta.length > 0} data-testid="ex-concluir"><Check className="ic" />Concluir execução</button>
        </div>
        {(r.fotos.length > 0 || Object.keys(r.respostas).length > 0) && <button type="button" className="btn ghost" onClick={() => void descartar()}>Descartar o que foi preenchido</button>}
      </div>
    </div>
  );
}
