// Comunicados da equipe (LX-12): quem recebe lê e confirma aqui; quem tem «comunicados.publicar» também publica, acompanha quem leu
// e confirmou, e arquiva. O sino e o push levam a esta tela. Reaproveita Tabs, Modal, Field, Switch e as classes do sino.
import "../shell/notificacoes.css";
import "./notificacoes-pagina.css";
import "./comunicados.css";
import { ArrowBendUpLeft, Megaphone, Plus, Users } from "@phosphor-icons/react";
import type { Schemas } from "@nitrous/api-client";
import { ApiError } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { fmtDiaHora } from "../lib/datas";
import { msgFixa, msgErro, msgErroLeitura, temErrosDeCampo } from "../lib/erro";
import { api, useCan } from "../lib/session";
import { useModoUI } from "../shell/modo-ui";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, Tabs, Textarea, useConfirm, useToast } from "../ui/ui";
import { AnexoComunicado, CartaoComunicado, COMUNICADOS_KEY } from "./comunicados-comum";
import { ComMicrofone } from "../ui/Microfone";

type Gestao = Schemas["Comunicado"];
type Aba = "recebidos" | "publicados" | "arquivados";
const POR_PAGINA = 20;
const PUBLICOS = [
  { value: "todos", label: "Toda a equipe" },
  { value: "lojas", label: "Pessoas de lojas" },
  { value: "grupos", label: "Grupos de acesso" },
  { value: "pessoas", label: "Pessoas específicas" },
];
const rotuloPublico = (c: Pick<Gestao, "publico" | "alvo_ids">) => (c.publico === "todos" ? "Toda a equipe" : `${PUBLICOS.find((p) => p.value === c.publico)?.label ?? c.publico} (${c.alvo_ids.length})`);

export function Comunicados() {
  const can = useCan();
  const toque = useModoUI() !== "desktop";
  const gere = can("comunicados.publicar|comunicados.ver_todos");
  const publica = can("comunicados.publicar");
  const [aba, setAba] = useState<Aba>("recebidos");
  const [novo, setNovo] = useState(false);
  const [page, setPage] = useState(1);
  const mudaAba = (a: Aba) => {
    setAba(a);
    setPage(1);
  };

  return (
    <div className="notif-pagina">
      <div className="page-head reveal" data-m14={toque ? "" : undefined}>
        <div>
          <div className="eyebrow">Início</div>
          <h1>Comunicados</h1>
        </div>
        <div className="actions">
          <Link to={"/notificacoes" as never} className="btn">
            Notificações
          </Link>
          {publica && (
            <button type="button" className="btn primary" onClick={() => setNovo(true)} data-testid="comunicado-novo">
              <Plus className="ic" /> Novo comunicado
            </button>
          )}
        </div>
      </div>
      {gere && (
        <Tabs
          className="com-tabs"
          value={aba}
          onChange={mudaAba}
          items={[
            { value: "recebidos", label: "Recebidos" },
            { value: "publicados", label: "Publicados" },
            { value: "arquivados", label: "Arquivados" },
          ]}
        />
      )}
      {aba === "recebidos" ? <Recebidos page={page} setPage={setPage} /> : <Publicados arquivados={aba === "arquivados"} page={page} setPage={setPage} />}
      {publica && <NovoComunicado open={novo} onClose={() => setNovo(false)} aoPublicar={() => (setNovo(false), mudaAba("publicados"))} />}
    </div>
  );
}

function Paginar({ total, page, setPage }: { total: number; page: number; setPage: (n: number) => void }) {
  const paginas = Math.max(1, Math.ceil(total / POR_PAGINA));
  if (total <= POR_PAGINA) return null;
  return (
    <div className="pager">
      <span>{total} comunicados</span>
      <div className="btns">
        <button type="button" className="btn" disabled={page <= 1} onClick={() => setPage(page - 1)}>
          Anterior
        </button>
        <span>
          {page} de {paginas}
        </span>
        <button type="button" className="btn" disabled={page >= paginas} onClick={() => setPage(page + 1)}>
          Próxima
        </button>
      </div>
    </div>
  );
}

function Recebidos({ page, setPage }: { page: number; setPage: (n: number) => void }) {
  const { data, isPending, isError, refetch } = useQuery({
    queryKey: [...COMUNICADOS_KEY, "recebidos", page],
    placeholderData: (a) => a,
    queryFn: () => api.call(api.client.GET("/comunicados", { params: { query: { page, per_page: POR_PAGINA } } })),
  });
  if (isPending) return <Spinner />;
  if (isError || !data)
    return (
      <div className="notif-estado" role="alert">
        <b>Não foi possível carregar os comunicados.</b>
        <button type="button" className="btn" onClick={() => refetch()}>
          Tentar novamente
        </button>
      </div>
    );
  if (data.items.length === 0) return <Empty icon={<Megaphone className="ic big" />} title="Nenhum comunicado" text="Os comunicados enviados pelo escritório à equipe aparecem aqui e no sino." />;
  return (
    <>
      <div className="com-lista" data-testid="comunicados-recebidos">
        {data.items.map((c) => (
          <CartaoComunicado key={c.id} c={c} />
        ))}
      </div>
      <Paginar total={data.total} page={page} setPage={setPage} />
    </>
  );
}

function Publicados({ arquivados, page, setPage }: { arquivados: boolean; page: number; setPage: (n: number) => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const publica = useCan()("comunicados.publicar");
  const [aberto, setAberto] = useState<string | null>(null);
  const { data, isPending, isError, refetch } = useQuery({
    queryKey: [...COMUNICADOS_KEY, "gestao", arquivados, page],
    placeholderData: (a) => a,
    queryFn: () => api.call(api.client.GET("/comunicados/gestao", { params: { query: { page, per_page: POR_PAGINA, arquivados: arquivados ? "sim" : undefined } } })),
  });
  const arquivar = useMutation({
    mutationFn: ({ id, arquivar }: { id: string; arquivar: boolean }) => api.call(api.client.POST(arquivar ? "/comunicados/{id}/arquivar" : "/comunicados/{id}/desarquivar", { params: { path: { id } } })),
    onSuccess: async (_, v) => {
      await Promise.all([qc.invalidateQueries({ queryKey: COMUNICADOS_KEY }), qc.invalidateQueries({ queryKey: ["notificacoes"] })]);
      toast(v.arquivar ? "Comunicado arquivado." : "Comunicado desarquivado.");
    },
    onError: (e) => toast(msgErro(e, "Não foi possível arquivar."), "erro"),
  });
  const pedirArquivar = async (c: Gestao) => {
    if (await confirm("Arquivar este comunicado?", "Ele é removido do sino e dos cartões da equipe. O registro de leitura e confirmação permanece aqui, em Arquivados.", "Arquivar")) arquivar.mutate({ id: c.id, arquivar: true });
  };
  if (isPending) return <Spinner />;
  if (isError || !data)
    return (
      <div className="notif-estado" role="alert">
        <b>Não foi possível carregar os comunicados.</b>
        <button type="button" className="btn" onClick={() => refetch()}>
          Tentar novamente
        </button>
      </div>
    );
  if (data.items.length === 0) return <Empty icon={<Megaphone className="ic big" />} title={arquivados ? "Nenhum comunicado arquivado" : "Nenhum comunicado publicado"} text={arquivados ? undefined : "Use «Novo comunicado» para enviar um comunicado à equipe."} />;
  return (
    <>
      <div className="com-lista" data-testid="comunicados-publicados">
        {data.items.map((c) => (
          <article key={c.id} className="com-gestao" data-testid="comunicado-gestao">
            <div className="com-gestao-topo">
              <div style={{ minWidth: 0 }}>
                <h3>{c.titulo}</h3>
                <small className="com-meta">
                  {[c.autor_nome && `de ${c.autor_nome}`, fmtDiaHora(c.publicado_em), rotuloPublico(c)].filter(Boolean).join(" · ")}
                </small>
              </div>
              <div className="com-acoes" style={{ marginTop: 0 }}>
                <button type="button" className="btn" onClick={() => setAberto(aberto === c.id ? null : c.id)} aria-expanded={aberto === c.id} data-testid="comunicado-quem-leu">
                  <Users className="ic" /> Confirmações de leitura
                </button>
                {publica && (
                  <button type="button" className="btn ghost" onClick={() => (arquivados ? arquivar.mutate({ id: c.id, arquivar: false }) : pedirArquivar(c))} disabled={arquivar.isPending} data-testid="comunicado-arquivar">
                    {arquivados ? (
                      <>
                        <ArrowBendUpLeft className="ic" /> Desarquivar
                      </>
                    ) : (
                      "Arquivar"
                    )}
                  </button>
                )}
              </div>
            </div>
            <p className="com-texto resumo">{c.texto}</p>
            {c.anexos.length > 0 && (
              <div className="com-anexos">
                {c.anexos.map((a) => (
                  <AnexoComunicado key={a.id} a={a} />
                ))}
              </div>
            )}
            <div className="com-numeros" data-testid="comunicado-numeros">
              <span>
                <b>{c.lidos}</b> de {c.destinatarios} leram
              </span>
              {c.exige_confirmacao && (
                <span>
                  <b>{c.confirmados}</b> de {c.destinatarios} confirmaram
                </span>
              )}
            </div>
            {aberto === c.id && <Leituras id={c.id} exige={c.exige_confirmacao} />}
          </article>
        ))}
      </div>
      <Paginar total={data.total} page={page} setPage={setPage} />
      {node}
    </>
  );
}

function Leituras({ id, exige }: { id: string; exige: boolean }) {
  const { data, isPending, isError } = useQuery({ queryKey: [...COMUNICADOS_KEY, "leituras", id], queryFn: () => api.call(api.client.GET("/comunicados/{id}/leituras", { params: { path: { id } } })) });
  if (isPending) return <Spinner />;
  if (isError || !data) return <small className="err" role="alert">Não foi possível carregar quem leu.</small>;
  return (
    <ul className="com-leituras" data-testid="comunicado-leituras">
      {data.map((l) => (
        <li key={l.user_id}>
          <span>
            {l.nome} <small>{l.grupo}</small>
          </span>
          <small className={l.lido_em ? "" : "pend"}>
            {exige && l.confirmado_em ? `Confirmou em ${fmtDiaHora(l.confirmado_em)}` : l.lido_em ? `Leu em ${fmtDiaHora(l.lido_em)}${exige ? " · confirmação pendente" : ""}` : "Não lido"}
          </small>
        </li>
      ))}
    </ul>
  );
}

function NovoComunicado({ open, onClose, aoPublicar }: { open: boolean; onClose: () => void; aoPublicar: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const opcoes = useQuery({ queryKey: [...COMUNICADOS_KEY, "opcoes"], enabled: open, queryFn: () => api.call(api.client.GET("/comunicados/opcoes")) });
  const [titulo, setTitulo] = useState("");
  const [texto, setTexto] = useState("");
  const [publico, setPublico] = useState("todos");
  const [alvos, setAlvos] = useState<string[]>([]);
  const [busca, setBusca] = useState("");
  const [exige, setExige] = useState(false);
  const [arquivo, setArquivo] = useState<File | null>(null);
  const [erro, setErro] = useState<Record<string, string>>({});
  const [enviando, setEnviando] = useState(false);

  const o = opcoes.data;
  // quem só acessa algumas lojas publica só para elas
  const efetivo = o && !o.todos ? "lojas" : publico;
  const publicos = o && !o.todos ? PUBLICOS.filter((p) => p.value === "lojas") : PUBLICOS;
  const destinos = efetivo === "lojas" ? o?.lojas : efetivo === "grupos" ? o?.grupos : efetivo === "pessoas" ? o?.pessoas : [];
  const filtrados = (destinos ?? []).filter((d) => d.nome.toLowerCase().includes(busca.trim().toLowerCase()));
  const trocaPublico = (v: string) => {
    setPublico(v);
    setAlvos([]);
    setBusca("");
  };
  const limpar = () => {
    setTitulo("");
    setTexto("");
    setPublico("todos");
    setAlvos([]);
    setBusca("");
    setExige(false);
    setArquivo(null);
    setErro({});
  };

  const publicar = async () => {
    setErro({});
    setEnviando(true);
    try {
      const novo = await api.call(api.client.POST("/comunicados", { body: { titulo, texto, publico: efetivo as "todos", alvo_ids: alvos, exige_confirmacao: exige } }));
      if (arquivo) await api.upload(`/anexos?entidade=comunicado&entidade_id=${novo.id}`, arquivo).catch((e) => toast(msgFixa(e, "O comunicado foi publicado, mas o anexo não foi enviado."), "erro"));
      await Promise.all([qc.invalidateQueries({ queryKey: COMUNICADOS_KEY }), qc.invalidateQueries({ queryKey: ["notificacoes"] })]);
      toast(`Comunicado enviado a ${novo.destinatarios} ${novo.destinatarios === 1 ? "pessoa" : "pessoas"}.`);
      limpar();
      aoPublicar();
    } catch (e) {
      setErro(e instanceof ApiError && temErrosDeCampo(e) ? e.fields : { geral: msgErro(e, "Não foi possível publicar.") });
    } finally {
      setEnviando(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Novo comunicado"
      wide
      footer={
        <>
          <button type="button" className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button type="button" className="btn primary" onClick={publicar} disabled={enviando || !titulo.trim() || !texto.trim()} data-testid="comunicado-publicar">
            {enviando ? "Publicando…" : "Publicar"}
          </button>
        </>
      }
    >
      <div className="com-form">
        {opcoes.isError && (
          <div className="notif-erro" role="alert">
            {msgErroLeitura(opcoes.error, "Não foi possível carregar as lojas, os grupos e as pessoas.")}
          </div>
        )}
        {erro.geral && (
          <div className="notif-erro" role="alert">
            {erro.geral}
          </div>
        )}
        <Field label="Título" req error={erro.titulo}>
          <Input value={titulo} maxLength={200} onChange={(e) => setTitulo(e.target.value)} data-testid="comunicado-titulo" />
        </Field>
        <Field label="Texto" req error={erro.texto}>
          <Textarea value={texto} maxLength={5000} onChange={(e) => setTexto(e.target.value)} data-testid="comunicado-texto" />
        </Field>
        <Field label="Destinatários" error={erro.publico}>
          <Select value={efetivo} onChange={(e) => trocaPublico(e.target.value)} options={publicos} data-testid="comunicado-publico" />
        </Field>
        {efetivo !== "todos" ? (
          <Field como="grupo" label={efetivo === "lojas" ? "Lojas" : efetivo === "grupos" ? "Grupos" : "Pessoas"} error={erro.alvo_ids} hint={alvos.length ? `${alvos.length} selecionada${alvos.length > 1 ? "s" : ""}` : "Toque para selecionar"}>
            <div>
              {efetivo === "pessoas" && <ComMicrofone aoTexto={setBusca}><Input type="search" value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Buscar pessoa" aria-label="Buscar pessoa" /></ComMicrofone>}
              <div className="com-destinos" role="group" aria-label="Destinos" data-testid="comunicado-destinos">
                {filtrados.map((d) => {
                  const on = alvos.includes(d.id);
                  return (
                    <button key={d.id} type="button" className={`chip ${on ? "on" : ""}`} aria-pressed={on} onClick={() => setAlvos((a) => (on ? a.filter((x) => x !== d.id) : [...a, d.id]))}>
                      {d.nome}
                      {d.grupo ? ` · ${d.grupo}` : ""}
                    </button>
                  );
                })}
              </div>
            </div>
          </Field>
        ) : null}
        <div className="com-form-linha">
          <div>
            <b>Exigir confirmação de leitura</b>
            <small style={{ display: "block", color: "var(--text-2)" }}>O comunicado fica em destaque até a pessoa confirmar.</small>
          </div>
          <Switch checked={exige} onChange={setExige} label="Exigir confirmação de leitura" />
        </div>
        <Field label="Anexo (opcional, até 5 MB)">
          <input type="file" onChange={(e) => setArquivo(e.target.files?.[0] ?? null)} data-testid="comunicado-arquivo" />
        </Field>
      </div>
    </Modal>
  );
}

export default Comunicados;
