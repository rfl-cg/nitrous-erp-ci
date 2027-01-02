import "./equipes.css";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { CaretDown, CaretRight, DotsSixVertical, PencilSimple, Plus, Trash, UsersThree } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { dataBR } from "../lib/format";
import { msgErroLocal, msgErro, temErrosDeCampo } from "../lib/erro";
import { destinosValidos, idsDaSubarvore, linhasDaArvore, podeMoverPara } from "../lib/equipes-arvore";
import { useLojas } from "../lib/listas-apoio";
import { api, useCan } from "../lib/session";
import { acaoDoConflito } from "../lib/versao-edicao";
import { useModoUI } from "../shell/modo-ui";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../ui/ErroCarregar";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, useConfirm, useToast } from "../ui/ui";
import { Head } from "./Configuracoes";
import { usePerguntaNoCelular } from "./secoesNoCelular";

// PERM-04 (permissoes-v2 §5.3 e §24): a árvore de equipes, os supervisores e os integrantes. Arrastar no computador; «Mover para…» em
// qualquer aparelho (toque, teclado e leitor de tela não dependem de arrastar nem de passar o mouse).

type Equipe = Schemas["Equipe"];
type Detalhe = Schemas["EquipeDetalhe"];
type Papel = "membro" | "supervisor";
type Form = { id?: string; versao?: string; nome: string; loja_id: string; pai_id: string; ativa: boolean };

const CHAVE = ["equipes"] as const;
const papelTexto: Record<Papel, string> = { membro: "Membro", supervisor: "Supervisor" };

export function Equipes() {
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const modo = useModoUI();
  const desktop = modo === "desktop";
  const podeGerir = can("config.equipes");
  const { confirm, node } = useConfirm();
  const pergunta = usePerguntaNoCelular();
  const lojas = useLojas();
  const consulta = useQuery({ queryKey: CHAVE, queryFn: () => api.call(api.client.GET("/equipes")) });
  const lista = useMemo(() => consulta.data ?? [], [consulta.data]);
  const [fechadas, setFechadas] = useState<Set<string>>(new Set());
  const [sel, setSel] = useState<string | null>(null);
  const [form, setForm] = useState<Form | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [erroForm, setErroForm] = useState("");
  const [mover, setMover] = useState<{ id: string; destino: string } | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const [arrastando, setArrastando] = useState<string | null>(null);
  const [sobre, setSobre] = useState<string | null>(null);

  const linhas = useMemo(() => linhasDaArvore(lista, fechadas), [lista, fechadas]);
  const porId = useMemo(() => new Map(lista.map((e) => [e.id, e])), [lista]);
  const nomeLoja = (id?: string | null) => (id ? (lojas.data ?? []).find((l) => l.id === id)?.nome : undefined);
  const selecionada = sel ? porId.get(sel) : undefined;

  const atualizar = () => qc.invalidateQueries({ queryKey: CHAVE });
  /** Os supervisores que alcançam os registros de quem está na equipe: os dela e os das equipes de cima. */
  const supervisoresDe = (id?: string | null) => {
    const nomes = new Set<string>();
    for (let e = id ? porId.get(id) : undefined; e; e = e.pai_id ? porId.get(e.pai_id) : undefined) for (const s of e.supervisores) nomes.add(s.nome);
    return [...nomes];
  };
  const nomesOu = (nomes: string[]) => (nomes.length ? nomes.join(", ") : "nenhum supervisor");

  /** Roda uma gravação: avisa o resultado e atualiza a árvore; o conflito de versão vira «Recarregar». */
  async function gravar(fn: () => Promise<unknown>, ok: string, falha: string) {
    setOcupado(true);
    try {
      await fn();
      await atualizar();
      toast(ok);
      return true;
    } catch (e) {
      toast(e instanceof ApiError && temErrosDeCampo(e) ? Object.values(e.fields)[0] : msgErro(e, falha), "erro", acaoDoConflito(e, () => void atualizar()));
      return false;
    } finally {
      setOcupado(false);
    }
  }

  const moverEquipe = (id: string, destino: string | null) => {
    const eq = porId.get(id);
    if (!eq) return Promise.resolve(false);
    return gravar(
      () => api.call(api.client.POST("/equipes/{id}/mover", { params: { path: { id } }, body: { pai_id: destino ?? undefined, versao: eq.atualizado_em } })),
      destino ? `${eq.nome} agora está em ${porId.get(destino)?.nome ?? "outra equipe"}.` : `${eq.nome} foi movida para o primeiro nível.`,
      "Não foi possível mover a equipe.",
    );
  };

  const soltar = async (alvo: string | null) => {
    const id = arrastando;
    setArrastando(null);
    setSobre(null);
    if (id && podeMoverPara(lista, id, alvo)) await moverEquipe(id, alvo);
  };
  const alvoDeSoltar = (alvo: string | null) => {
    if (!podeGerir || !desktop || !arrastando) return {};
    const valido = podeMoverPara(lista, arrastando, alvo);
    return {
      onDragOver: (e: React.DragEvent) => {
        if (!valido) return;
        e.preventDefault();
        setSobre(alvo ?? "");
      },
      onDragLeave: () => setSobre((s) => (s === (alvo ?? "") ? null : s)),
      onDrop: (e: React.DragEvent) => {
        e.preventDefault();
        void soltar(alvo);
      },
    };
  };

  function abrirForm(eq?: Equipe, paiInicial = "") {
    setErros({});
    setErroForm("");
    setForm(eq ? { id: eq.id, versao: eq.atualizado_em, nome: eq.nome, loja_id: eq.loja_id ?? "", pai_id: eq.pai_id ?? "", ativa: eq.ativa } : { nome: "", loja_id: "", pai_id: paiInicial, ativa: true });
  }

  async function salvarForm() {
    if (!form || ocupado) return;
    const antes = form.id ? porId.get(form.id) : undefined;
    // no celular, desativar ou trocar de equipe superior muda o alcance: pergunta antes
    if (antes && (form.ativa !== antes.ativa || form.pai_id !== (antes.pai_id ?? ""))) {
      const afetados = nomesOu([...new Set([...supervisoresDe(antes.id), ...supervisoresDe(form.pai_id)])]);
      if (!(await pergunta.perguntar("Alterar o acesso desta equipe?", `A alteração em ${antes.nome} muda o alcance destes supervisores: ${afetados}.`, "Alterar acesso"))) return;
    }
    setOcupado(true);
    setErros({});
    setErroForm("");
    try {
      const corpo = { nome: form.nome, loja_id: form.loja_id || undefined, pai_id: form.pai_id || undefined, ativa: form.ativa };
      const salva: Detalhe = form.id
        ? await api.call(api.client.PUT("/equipes/{id}", { params: { path: { id: form.id } }, body: { ...corpo, versao: form.versao } }))
        : await api.call(api.client.POST("/equipes", { body: corpo }));
      await atualizar();
      toast(form.id ? "Equipe salva." : "Equipe criada.");
      setForm(null);
      setSel(salva.id);
    } catch (e) {
      const acao = acaoDoConflito(e, () => void atualizar());
      if (acao) toast(msgErroLocal(e, "A equipe foi alterada."), "erro", acao);
      else if (e instanceof ApiError && temErrosDeCampo(e)) setErros(e.fields);
      else setErroForm(msgErro(e, "Não foi possível salvar a equipe."));
    } finally {
      setOcupado(false);
    }
  }

  async function excluir(eq: Equipe) {
    const alcance = pergunta.celular ? ` Perdem o alcance sobre os integrantes: ${nomesOu(supervisoresDe(eq.id))}.` : "";
    if (!(await confirm("Excluir equipe?", `${eq.nome} deixa de existir como equipe. Os integrantes permanecem cadastrados.${alcance}`, "Excluir", true, "Cancelar", pergunta.celular))) return;
    const ok = await gravar(() => api.call(api.client.DELETE("/equipes/{id}", { params: { path: { id: eq.id } } })), "Equipe excluída.", "Não foi possível excluir a equipe.");
    if (ok && sel === eq.id) setSel(null);
  }

  const alternar = (id: string) =>
    setFechadas((s) => {
      const n = new Set(s);
      if (!n.delete(id)) n.add(id);
      return n;
    });

  const painel = selecionada ? (
    <PainelEquipe
      key={selecionada.id}
      eq={selecionada}
      podeGerir={podeGerir}
      nomeLoja={nomeLoja(selecionada.loja_id)}
      aoEditar={() => abrirForm(selecionada)}
      aoSubequipe={() => abrirForm(undefined, selecionada.id)}
      aoMover={() => setMover({ id: selecionada.id, destino: selecionada.pai_id ?? "" })}
      aoExcluir={() => void excluir(selecionada)}
    />
  ) : (
    <Empty icon={<UsersThree className="ic" />} title="Selecione uma equipe" text="Os supervisores, os integrantes e as subequipes dela aparecem aqui." />
  );

  const destinos = mover ? destinosValidos(lista, mover.id) : [];
  const opcoesPai = (idEdicao?: string) => {
    const fora = idEdicao ? idsDaSubarvore(lista, idEdicao) : new Set<string>();
    return linhasDaArvore(lista, new Set())
      .filter((l) => !fora.has(l.equipe.id))
      .map((l) => ({ value: l.equipe.id, label: `${"— ".repeat(l.nivel)}${l.equipe.nome}` }));
  };

  return (
    <div className="equipes-cfg">
      <Head titulo="Equipes">
        {podeGerir && (
          <button className="btn primary" onClick={() => abrirForm()} data-testid="equipe-nova">
            <Plus className="ic plus" />
            Nova equipe
          </button>
        )}
      </Head>
      {node}
      {pergunta.node}
      <p className="muted eq-intro">
        O supervisor de uma equipe alcança, no escopo «equipe» das permissões que já possui, os integrantes dela e os de todas as subequipes. A função de supervisor não concede permissões.
        {podeGerir && desktop ? " Arraste uma equipe sobre outra para torná-la subequipe, ou use «Mover para…»." : ""}
      </p>
      <AvisoAtualizar q={consulta} />
      {estadoDaLista(consulta, lista.length === 0) === "carregando" && <Spinner />}
      {estadoDaLista(consulta, lista.length === 0) === "erro" && <ErroCarregar q={consulta} oque="as equipes" />}
      {estadoDaLista(consulta, lista.length === 0) === "vazio" && (
        <Empty
          icon={<UsersThree className="ic" />}
          title="Nenhuma equipe ainda"
          text="Crie a primeira equipe e inclua o supervisor e os integrantes."
          action={podeGerir ? <button className="btn primary" onClick={() => abrirForm()}>Nova equipe</button> : undefined}
        />
      )}
      {lista.length > 0 && (
        <div className="eq-corpo">
          <section className="eq-arvore card" aria-label="Árvore de equipes">
            {podeGerir && desktop && (
              <div className={`eq-raiz${sobre === "" ? " alvo" : ""}`} data-testid="equipe-raiz" {...alvoDeSoltar(null)}>
                Primeiro nível
              </div>
            )}
            <ul className="eq-lista">
              {linhas.map(({ equipe: e, nivel, temFilhas }) => (
                <li
                  key={e.id}
                  className={`eq-no${sel === e.id ? " sel" : ""}${sobre === e.id ? " alvo" : ""}${arrastando === e.id ? " arrastando" : ""}${e.ativa ? "" : " inativa"}`}
                  style={{ ["--n" as string]: nivel }}
                  data-testid="equipe-no"
                  data-nome={e.nome}
                  draggable={podeGerir && desktop}
                  onDragStart={(ev) => {
                    ev.dataTransfer.setData("text/plain", e.id);
                    ev.dataTransfer.effectAllowed = "move";
                    setArrastando(e.id);
                  }}
                  onDragEnd={() => (setArrastando(null), setSobre(null))}
                  {...alvoDeSoltar(e.id)}
                >
                  {podeGerir && desktop && <DotsSixVertical className="ic eq-alca" aria-hidden />}
                  {temFilhas ? (
                    <button type="button" className="eq-seta" aria-expanded={!fechadas.has(e.id)} aria-label={`${fechadas.has(e.id) ? "Abrir" : "Recolher"} ${e.nome}`} onClick={() => alternar(e.id)}>
                      {fechadas.has(e.id) ? <CaretRight className="ic" /> : <CaretDown className="ic" />}
                    </button>
                  ) : (
                    <span className="eq-seta vazio" aria-hidden />
                  )}
                  <button type="button" className="eq-nome" data-testid="equipe-abrir" aria-current={sel === e.id ? "true" : undefined} onClick={() => setSel(e.id)}>
                    <b>{e.nome}</b>
                    <small>
                      {e.supervisores.length ? `Supervisão: ${e.supervisores.map((s) => s.nome).join(", ")}` : "Sem supervisor"} · {e.membros} {e.membros === 1 ? "membro" : "membros"}
                      {e.ativa ? "" : " · Inativa"}
                    </small>
                  </button>
                  {podeGerir && (
                    <button type="button" className="btn sm eq-mover" aria-label={`Mover ${e.nome} para…`} onClick={() => setMover({ id: e.id, destino: e.pai_id ?? "" })}>
                      Mover para…
                    </button>
                  )}
                </li>
              ))}
            </ul>
          </section>
          {desktop && <section className="eq-painel card" aria-label="Equipe selecionada">{painel}</section>}
        </div>
      )}
      {!desktop && selecionada && (
        <Modal open onClose={() => setSel(null)} title={selecionada.nome} wide>
          {painel}
        </Modal>
      )}

      <Modal
        open={!!form}
        onClose={() => setForm(null)}
        title={form?.id ? "Editar equipe" : "Nova equipe"}
        footer={
          <button className="btn primary" disabled={ocupado} onClick={() => void salvarForm()} data-testid="equipe-salvar">
            {form?.id ? "Salvar" : "Criar equipe"}
          </button>
        }
      >
        {form && (
          <div className="eq-form">
            {erroForm && <p role="alert" className="aviso-erro">{erroForm}</p>}
            <Field label="Nome" req error={erros.nome}>
              <Input autoFocus value={form.nome} maxLength={80} onChange={(e) => setForm({ ...form, nome: e.target.value })} data-testid="equipe-nome" />
            </Field>
            <Field label="Equipe superior" error={erros.pai_id} hint="Vazio = equipe de primeiro nível">
              <Select aria-label="Equipe superior" value={form.pai_id} placeholder="Primeiro nível" options={opcoesPai(form.id)} onChange={(e) => setForm({ ...form, pai_id: e.target.value })} />
            </Field>
            <ErroOpcoes q={lojas} oque="as lojas" />
            <Field label="Loja" error={erros.loja_id} hint="Opcional">
              <Select aria-label="Loja" value={form.loja_id} placeholder="Nenhuma loja em especial" options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} onChange={(e) => setForm({ ...form, loja_id: e.target.value })} />
            </Field>
            {form.id && (
              <div className="toggle-row">
                <div>
                  <b>Equipe ativa</b>
                  <small>Equipe inativa não concede alcance, nem aos próprios integrantes.</small>
                </div>
                <Switch checked={form.ativa} onChange={(v) => setForm({ ...form, ativa: v })} label="Equipe ativa" />
              </div>
            )}
          </div>
        )}
      </Modal>

      <Modal
        open={!!mover}
        onClose={() => setMover(null)}
        title={`Mover ${mover ? (porId.get(mover.id)?.nome ?? "") : ""} para…`}
        footer={
          <button
            className="btn primary"
            disabled={ocupado || !mover || !podeMoverPara(lista, mover.id, mover.destino || null)}
            data-testid="equipe-mover-confirmar"
            onClick={async () => {
              if (!mover) return;
              if (await moverEquipe(mover.id, mover.destino || null)) setMover(null);
            }}
          >
            Mover
          </button>
        }
      >
        {mover && (
          <div className="eq-form">
            <p className="muted">As subequipes são movidas junto. Não é possível mover a equipe para dentro dela mesma ou de uma subequipe.</p>
            {modo === "celular" && <p className="note warn">Altera o acesso: os integrantes de {porId.get(mover.id)?.nome ?? "esta equipe"} e das subequipes deixam de ser alcançados por {nomesOu(supervisoresDe(porId.get(mover.id)?.pai_id))} e passam a ser alcançados por {nomesOu(supervisoresDe(mover.destino))}.</p>}
            <Field label="Equipe de destino">
              <Select
                aria-label="Equipe de destino"
                value={mover.destino}
                placeholder="Primeiro nível (fora de qualquer equipe)"
                options={destinos.map((d) => ({ value: d.equipe.id, label: `${"— ".repeat(d.nivel)}${d.equipe.nome}` }))}
                onChange={(e) => setMover({ ...mover, destino: e.target.value })}
              />
            </Field>
          </div>
        )}
      </Modal>
    </div>
  );
}

function PainelEquipe({ eq, podeGerir, nomeLoja, aoEditar, aoSubequipe, aoMover, aoExcluir }: {
  eq: Equipe;
  podeGerir: boolean;
  nomeLoja?: string;
  aoEditar: () => void;
  aoSubequipe: () => void;
  aoMover: () => void;
  aoExcluir: () => void;
}) {
  const toast = useToast();
  const qc = useQueryClient();
  const detalhe = useQuery({ queryKey: [...CHAVE, "detalhe", eq.id], queryFn: () => api.call(api.client.GET("/equipes/{id}", { params: { path: { id: eq.id } } })) });
  const usuarios = useQuery({ queryKey: [...CHAVE, "usuarios"], queryFn: () => api.call(api.client.GET("/equipes/usuarios")), enabled: podeGerir });
  const [novo, setNovo] = useState({ usuario_id: "", papel: "membro" as Papel, desde: "", ate: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [ocupado, setOcupado] = useState(false);
  const integrantes = detalhe.data?.integrantes ?? [];
  const jaTem = (u: string) => integrantes.some((i) => i.usuario_id === u && i.papel === novo.papel);
  const opcoes = (usuarios.data ?? []).filter((u) => !jaTem(u.id)).map((u) => ({ value: u.id, label: u.nome }));

  // CEL-17A: no celular, mudar quem está na equipe muda o alcance: pergunta antes e diz quem é afetado
  const pergunta = usePerguntaNoCelular();
  const perguntar = (nome: string, papel: Papel, entra: boolean) =>
    pergunta.perguntar(
      entra ? "Incluir integrante e alterar o acesso?" : "Remover integrante e alterar o acesso?",
      papel === "supervisor"
        ? `${nome} ${entra ? "passa a alcançar" : "deixa de alcançar"} os registros dos integrantes de ${eq.nome} e das subequipes, no escopo «equipe».`
        : `Os supervisores de ${eq.nome} ${entra ? "passam a alcançar" : "deixam de alcançar"} os registros de ${nome}, no escopo «equipe».`,
      "Alterar acesso",
    );

  async function adicionar() {
    if (!novo.usuario_id || ocupado) return;
    if (!(await perguntar(opcoes.find((o) => o.value === novo.usuario_id)?.label ?? "A pessoa", novo.papel, true))) return;
    setOcupado(true);
    setErros({});
    try {
      await api.call(api.client.POST("/equipes/{id}/integrantes", { params: { path: { id: eq.id } }, body: { usuario_id: novo.usuario_id, papel: novo.papel, desde: novo.desde || undefined, ate: novo.ate || undefined } }));
      await qc.invalidateQueries({ queryKey: CHAVE });
      toast(novo.papel === "supervisor" ? "Supervisor adicionado." : "Membro adicionado.");
      setNovo({ ...novo, usuario_id: "", desde: "", ate: "" });
    } catch (e) {
      if (e instanceof ApiError && temErrosDeCampo(e)) setErros(e.fields);
      else toast(msgErro(e, "Não foi possível adicionar."), "erro");
    } finally {
      setOcupado(false);
    }
  }

  async function remover(usuario: string, papel: Papel, nome: string) {
    if (!(await perguntar(nome, papel, false))) return;
    setOcupado(true);
    try {
      await api.call(api.client.DELETE("/equipes/{id}/integrantes/{usuario_id}/{papel}", { params: { path: { id: eq.id, usuario_id: usuario, papel } } }));
      await qc.invalidateQueries({ queryKey: CHAVE });
      toast(`${nome} foi removido da equipe como ${papelTexto[papel].toLowerCase()}.`);
    } catch (e) {
      toast(msgErro(e, "Não foi possível remover."), "erro");
    } finally {
      setOcupado(false);
    }
  }

  const grupo = (papel: Papel, titulo: string, vazio: string) => {
    const itens = integrantes.filter((i) => i.papel === papel);
    return (
      <section className="eq-grupo" aria-label={titulo}>
        <h3>{titulo} <span className="muted">({itens.length})</span></h3>
        {itens.length === 0 ? (
          <p className="muted">{vazio}</p>
        ) : (
          <ul className="eq-pessoas">
            {itens.map((i) => (
              <li key={`${i.usuario_id}-${i.papel}`} data-testid="equipe-integrante">
                <span>
                  <b>{i.nome}</b>
                  {(i.desde || i.ate) && <small className="muted"> · {i.desde ? `desde ${dataBR(`${i.desde}T12:00:00`)}` : ""}{i.desde && i.ate ? " " : ""}{i.ate ? `até ${dataBR(`${i.ate}T12:00:00`)}` : ""}</small>}
                </span>
                {podeGerir && (
                  <button type="button" className="btn sm" aria-label={`Remover ${i.nome} de ${titulo.toLowerCase()}`} disabled={ocupado} onClick={() => void remover(i.usuario_id, papel, i.nome)}>
                    <Trash className="ic" />
                    Remover
                  </button>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>
    );
  };

  return (
    <div className="eq-detalhe">
      {pergunta.node}
      <header className="eq-cabeca">
        <div>
          <h2>{eq.nome}</h2>
          <p className="muted">
            {eq.ativa ? "Ativa" : "Inativa"}
            {nomeLoja ? ` · ${nomeLoja}` : ""}
            {eq.profundidade > 0 ? ` · ${eq.profundidade} ${eq.profundidade === 1 ? "nível" : "níveis"} abaixo do topo` : " · Primeiro nível"}
          </p>
        </div>
        {podeGerir && (
          <div className="eq-acoes">
            <button className="btn sm" onClick={aoEditar}><PencilSimple className="ic" />Editar</button>
            <button className="btn sm" onClick={aoSubequipe}><Plus className="ic" />Subequipe</button>
            <button className="btn sm" onClick={aoMover}>Mover para…</button>
            <button className="btn sm danger" onClick={aoExcluir}><Trash className="ic" />Excluir</button>
          </div>
        )}
      </header>
      {estadoDaLista(detalhe, false) === "carregando" && <Spinner />}
      {estadoDaLista(detalhe, false) === "erro" && <ErroCarregar q={detalhe} oque="a equipe" />}
      {detalhe.data && (
        <>
          {grupo("supervisor", "Supervisores", "Sem supervisor: nenhuma pessoa alcança esta equipe pelo escopo «equipe».")}
          {grupo("membro", "Membros", "Nenhum membro ainda.")}
        </>
      )}
      {podeGerir && detalhe.data && (
        <section className="eq-add" aria-label="Adicionar pessoa">
          <h3>Adicionar pessoa</h3>
          <ErroOpcoes q={usuarios} oque="as pessoas" />
          <div className="eq-add-campos">
            <Field label="Pessoa" error={erros.usuario_id}>
              <Select aria-label="Pessoa" value={novo.usuario_id} placeholder="Selecione…" options={opcoes} onChange={(e) => setNovo({ ...novo, usuario_id: e.target.value })} data-testid="equipe-pessoa" />
            </Field>
            <Field label="Papel" error={erros.papel}>
              <Select aria-label="Papel" value={novo.papel} options={[{ value: "membro", label: "Membro" }, { value: "supervisor", label: "Supervisor" }]} onChange={(e) => setNovo({ ...novo, papel: e.target.value as Papel, usuario_id: "" })} data-testid="equipe-papel" />
            </Field>
            <Field label="Desde" error={erros.desde} hint="Opcional">
              <Input type="date" value={novo.desde} onChange={(e) => setNovo({ ...novo, desde: e.target.value })} />
            </Field>
            <Field label="Até" error={erros.ate} hint="Opcional">
              <Input type="date" value={novo.ate} onChange={(e) => setNovo({ ...novo, ate: e.target.value })} />
            </Field>
          </div>
          <button className="btn primary" disabled={!novo.usuario_id || ocupado} onClick={() => void adicionar()} data-testid="equipe-adicionar">
            Adicionar
          </button>
        </section>
      )}
    </div>
  );
}
