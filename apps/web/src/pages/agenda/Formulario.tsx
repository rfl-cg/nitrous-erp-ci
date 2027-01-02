import { ApiError } from "@nitrous/api-client";
import { ArrowSquareOut, Bell, CalendarBlank, Check, Clock, Lock, MapPin, PencilSimple, Repeat, Trash, User, X } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { api, useCan, useMe } from "../../lib/session";
import { buscarClientesCadastro, RECENTES_CLIENTE } from "../../lib/listas-apoio";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { Button, Drawer, Field, Input, InputInteiro, Modal, useToast } from "../../ui/ui";
import { ErroOpcoes, opcoesFalharam } from "../../ui/ErroCarregar";
import { BuscaSelect } from "../itens/comum";
import { idsDe, Ocupacao, Participantes, RespostaConvite, SeletorEquipe } from "./Equipe";
import { n2 } from "../../lib/numeros";
import { camadaDe, chaveItem, COD_DIA, descreveRegra, diaDaMensal, diaLongo, diaSemana, DOW, ESCOPOS, hojeISO, horaDe, iconeDoItem, instante, lerRegra, montaRegra, nomeDoTipo, quandoTexto, SEM_REPETICAO, TIPOS, UNIDADE, type Escopo, type Item, type Repeticao } from "./comum";
import { temErrosDeCampo } from "../../lib/erro";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { PessoaSugerida } from "../../ui/Sugestao";
import "./agenda.css"; // o formulário também abre de fora da Agenda (retorno e tarefas da conta)

export type Rascunho = Partial<{
  tipo: Item["tipo"];
  titulo: string;
  dia: string;
  horaIni: string;
  horaFim: string;
  diaTodo: boolean;
  cliente: { id: string; nome: string } | null;
  origemTipo: "pedido" | "pessoa" | "visita" | "lancamento" | "compra" | "item" | "nota" | "";
  origemId: string;
  descricao: string;
}>;

const LEMBRETES = [
  { v: "padrao", r: "Padrão" },
  { v: "nenhum", r: "Sem aviso" },
  { v: "0", r: "Imediato" },
  { v: "15", r: "15 min antes" },
  { v: "30", r: "30 min antes" },
  { v: "60", r: "1 h antes" },
  { v: "1440", r: "1 dia antes" },
];

const REPETIR = [
  { v: "", r: "Não se repete" },
  { v: "DAILY", r: "Todo dia" },
  { v: "WEEKLY", r: "Toda semana" },
  { v: "MONTHLY", r: "Todo mês" },
  { v: "YEARLY", r: "Todo ano" },
] as const;

/** Pergunta «Só este / Este e os próximos / Todos» antes de mudar ou apagar um item que se repete. */
export function EscopoModal({ aberto, titulo, acao, perigo, carregando, descSoEsta, onEscolher, onFechar }: { aberto: boolean; titulo: string; acao: string; perigo?: boolean; carregando?: boolean; descSoEsta?: string; onEscolher: (e: Escopo) => void; onFechar: () => void }) {
  const [esc, setEsc] = useState<Escopo>("so_esta");
  useReiniciarAoTrocar(aberto, () => { if (aberto) setEsc("so_esta"); });
  return (
    <Modal
      open={aberto}
      onClose={onFechar}
      title={titulo}
      footer={
        <>
          <button className="btn ghost" onClick={onFechar}>Cancelar</button>
          <Button className={`btn ${perigo ? "danger" : "primary"}`} carregando={carregando} onClick={() => onEscolher(esc)} data-testid="agenda-escopo-confirmar">{acao}</Button>
        </>
      }
    >
      <div className="ag-escopo" role="radiogroup" aria-label="Abrangência" data-testid="agenda-escopo">
        {ESCOPOS.map((o) => (
          <label key={o.v} className={esc === o.v ? "on" : ""}>
            <input type="radio" name="agenda-escopo" checked={esc === o.v} onChange={() => setEsc(o.v)} data-testid={`agenda-escopo-${o.v}`} />
            <span><b>{o.r}</b><small>{o.v === "so_esta" && descSoEsta ? descSoEsta : o.d}</small></span>
          </label>
        ))}
      </div>
    </Modal>
  );
}

/** Invalida a agenda e o resumo do dia depois de uma gravação. */
// Devolve a busca nova da agenda. Quem exclui ou divide uma série espera por ela antes de fechar: com a lista velha na tela, o
// toque seguinte abria a data que acabou de sair e gravar nela dava 404.
export function useRecarregarAgenda() {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: ["painel"] });
    return qc.invalidateQueries({ queryKey: ["agenda"] });
  };
}

/** Novo item ou edição de um item próprio. */
export function FormularioItem({ aberto, onFechar, item, rascunho, onSalvo }: { aberto: boolean; onFechar: () => void; item?: Item | null; rascunho?: Rascunho; onSalvo?: (it: Item) => void }) {
  const toast = useToast();
  const recarregar = useRecarregarAgenda();
  const [tipo, setTipo] = useState<Item["tipo"]>("compromisso");
  const [titulo, setTitulo] = useState("");
  const [dia, setDia] = useState(hojeISO());
  const [horaIni, setHoraIni] = useState("09:00");
  const [horaFim, setHoraFim] = useState("");
  const [diaTodo, setDiaTodo] = useState(false);
  const [local, setLocal] = useState("");
  const [descricao, setDescricao] = useState("");
  const [privado, setPrivado] = useState(false);
  const [cliente, setCliente] = useState<{ id: string; nome: string } | null>(null);
  const [lembrete, setLembrete] = useState("padrao");
  const [email, setEmail] = useState(false);
  const [rep, setRep] = useState<Repeticao>(SEM_REPETICAO);
  const [atribuido, setAtribuido] = useState<string[]>([]);
  const [convidados, setConvidados] = useState<string[]>([]);
  const [repMudou, setRepMudou] = useState(false);
  const [perguntaEscopo, setPerguntaEscopo] = useState(false);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  // o foco no título sem rolar: com o `autoFocus`, a folha do celular ainda subindo rolava o formulário para o meio
  const campoTitulo = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (aberto) campoTitulo.current?.focus({ preventScroll: true });
  }, [aberto]);
  const can = useCan();
  const me = useMe().data;
  // AG-08: «Atribuir a» (tarefa e retorno) e «Convidar» (compromisso) só para quem tem agenda.atribuir e é dono do item.
  const equipeLiberada = can("agenda.atribuir") && (!item || (item.camada === "meus" && !item.somente_leitura));
  const pessoasQ = useQuery({ queryKey: ["agenda", "pessoas"], enabled: aberto && equipeLiberada, queryFn: () => api.call(api.client.GET("/agenda/pessoas")), staleTime: 60_000 });
  const pessoas = (pessoasQ.data ?? []).filter((p) => p.id !== me?.user_id);
  const nomes = Object.fromEntries((pessoasQ.data ?? []).map((p) => [p.id, p.nome]));
  // a lista da equipe falhou (TD-ERRO-LISTAS-e): o campo aparece com «Tentar de novo» em vez de sumir, como se a empresa não tivesse equipe
  const comEquipe = pessoas.length > 0 || opcoesFalharam(pessoasQ);
  const mudaRep = (p: Partial<Repeticao>) => { setRep((r) => ({ ...r, ...p })); setRepMudou(true); };

  useEffect(() => {
    if (!aberto) return;
    setErros({});
    setPerguntaEscopo(false);
    setRepMudou(false);
    if (item) {
      setRep(lerRegra(item.repetir));
      setTipo(item.tipo as Item["tipo"]);
      setTitulo(item.titulo);
      setDia(item.dia);
      setDiaTodo(item.dia_todo);
      setHoraIni(item.dia_todo ? "09:00" : horaDe(item.inicio));
      setHoraFim(item.fim ? horaDe(item.fim) : "");
      setLocal(item.local);
      setDescricao(item.descricao);
      setPrivado(item.visibilidade === "privado");
      setCliente(item.pessoa_id ? { id: item.pessoa_id, nome: item.pessoa_nome } : null);
      const sino = item.lembretes.find((l) => l.canal === "sino");
      setLembrete(item.lembretes.length === 0 ? "nenhum" : sino ? String(sino.antes_min) : "padrao");
      setEmail(item.lembretes.some((l) => l.canal === "email"));
      setAtribuido(idsDe(item, "atribuido"));
      setConvidados(idsDe(item, "participante"));
    } else {
      setTipo(rascunho?.tipo ?? "compromisso");
      setTitulo(rascunho?.titulo ?? "");
      setDia(rascunho?.dia ?? hojeISO());
      setHoraIni(rascunho?.horaIni ?? "09:00");
      setHoraFim(rascunho?.horaFim ?? "");
      setDiaTodo(rascunho?.diaTodo ?? false);
      setLocal("");
      setDescricao(rascunho?.descricao ?? "");
      setPrivado(false);
      setCliente(rascunho?.cliente ?? null);
      setLembrete("padrao");
      setEmail(false);
      setRep(SEM_REPETICAO);
      setAtribuido([]);
      setConvidados([]);
    }
  }, [aberto, item, rascunho]);

  const grava = useMutation({
    mutationFn: async (escopo?: Escopo) => {
      const f: Record<string, string> = {};
      if (!titulo.trim()) f.titulo = "Informe o título.";
      if (tipo === "retorno" && !cliente) f.pessoa_id = "Selecione o cliente do retorno.";
      if (!dia) f.inicio = "Informe o dia.";
      else if (!diaTodo && !horaIni) f.inicio = "Informe a hora.";
      if (!diaTodo && horaFim && horaFim < horaIni) f.fim = "O fim não pode ser anterior ao início.";
      if (rep.freq && rep.fim === "ate" && !rep.ate) f.repetir = "Informe até quando se repete.";
      if (Object.keys(f).length) {
        setErros(f);
        irParaErro();
        throw new Error("");
      }
      setErros({});
      const todo = diaTodo;
      const inicio = instante(dia, todo ? "00:00" : horaIni);
      const fim = !todo && horaFim ? instante(dia, horaFim) : undefined;
      let lembretes: { antes_min: number; canal: "sino" | "email" }[] | undefined;
      if (lembrete === "nenhum") lembretes = [];
      else if (lembrete !== "padrao") {
        lembretes = [{ antes_min: Number(lembrete), canal: "sino" }];
        if (email) lembretes.push({ antes_min: Number(lembrete), canal: "email" });
      } else if (email) lembretes = [{ antes_min: 15, canal: "sino" }, { antes_min: 15, canal: "email" }];
      const regra = montaRegra(rep, dia);
      if (item) {
        const serie = !!item.repetir;
        // «Só este» muda só o título e o horário da data; o resto vale para a série (ou para este e os próximos).
        const body = escopo === "so_esta"
          ? { titulo, inicio, fim, escopo, ocorrencia: item.ocorrencia }
          : {
              titulo, descricao, local, inicio, fim, sem_fim: !fim, dia_todo: todo, visibilidade: (privado ? "privado" : "equipe") as "privado" | "equipe", pessoa_id: cliente?.id, lembretes,
              ...(serie ? { escopo: escopo ?? ("todas" as Escopo), ocorrencia: item.ocorrencia } : {}),
              ...(repMudou ? { repetir: regra } : {}),
            };
        const salvo = await api.call(api.client.PATCH("/agenda/itens/{id}", { params: { path: { id: item.id } }, body }));
        // Quem recebe ou é convidado muda por uma chamada própria (a lista substitui a atual).
        const antes = tipo === "compromisso" ? idsDe(item, "participante") : idsDe(item, "atribuido");
        const depois = tipo === "compromisso" ? convidados : atribuido;
        if (equipeLiberada && escopo !== "so_esta" && (antes.length !== depois.length || antes.some((x) => !depois.includes(x)))) {
          return api.call(api.client.PUT("/agenda/itens/{id}/participantes", { params: { path: { id: item.id } }, body: tipo === "compromisso" ? { convidados } : { atribuir_a: atribuido[0] } }));
        }
        return salvo;
      }
      return api.call(
        api.client.POST("/agenda/itens", {
          body: {
            tipo: tipo as "compromisso" | "tarefa" | "lembrete" | "retorno", titulo, descricao, local, inicio, fim, dia_todo: todo, visibilidade: privado ? "privado" : "equipe", pessoa_id: cliente?.id,
            origem_tipo: (rascunho?.origemTipo || undefined) as Item["origem_tipo"] | undefined, origem_id: rascunho?.origemId || undefined, lembretes, repetir: regra || undefined,
            ...(equipeLiberada && tipo === "compromisso" && convidados.length ? { convidados } : {}),
            ...(equipeLiberada && (tipo === "tarefa" || tipo === "retorno") && atribuido[0] ? { atribuir_a: atribuido[0] } : {}),
          },
        }),
      );
    },
    onSuccess: async (it) => {
      await recarregar();
      setPerguntaEscopo(false);
      toast(item ? "Item atualizado" : "Item criado");
      onSalvo?.(it);
      onFechar();
    },
    onError: (e: Error) => {
      setPerguntaEscopo(false);
      if (e instanceof ApiError) {
        setErros(e.fields);
        if (!temErrosDeCampo(e)) toast(e.message, "erro");
        else irParaErro();
      } else if (e.message) toast(e.message, "erro");
    },
  });

  // Item que já se repete: pergunta o alcance da mudança antes de gravar.
  const salvar = () => (item?.repetir ? setPerguntaEscopo(true) : grava.mutate(undefined));
  const setDiaSemana = (c: string) => mudaRep({ dias: rep.dias.includes(c) ? rep.dias.filter((x) => x !== c) : [...rep.dias, c] });

  return (
    <>
    <Modal
      open={aberto}
      onClose={onFechar}
      title={item ? "Editar item" : "Novo item"}
      footer={
        <>
          <button className="btn ghost" onClick={onFechar}>Cancelar</button>
          <Button className="btn primary" carregando={grava.isPending} onClick={() => salvar()} data-testid="agenda-salvar">Salvar</Button>
        </>
      }
    >
      <form className="ag-form" onSubmit={(e) => { e.preventDefault(); salvar(); }} data-testid="agenda-form">
        {!item && (
          <div className="ag-tipos" role="group" aria-label="Tipo do item">
            {TIPOS.map((t) => (
              <button type="button" key={t.valor} aria-pressed={tipo === t.valor} onClick={() => setTipo(t.valor)} data-testid={`agenda-tipo-${t.valor}`}>
                <t.icone weight={tipo === t.valor ? "fill" : "regular"} />
                {t.nome}
              </button>
            ))}
          </div>
        )}
        <Field label="Título" req error={erros.titulo}>
          <Input value={titulo} onChange={(e) => setTitulo(e.target.value)} maxLength={160} ref={campoTitulo} placeholder={tipo === "retorno" ? "Ex.: Ligar para o cliente" : "Ex.: Reunião de metas"} data-testid="agenda-titulo" />
        </Field>
        {tipo === "retorno" && (
          <Field como="div" label="Cliente" req error={erros.pessoa_id}>
            {cliente ? (
              <div className="ag-kv" style={{ alignItems: "center" }}>
                <User className="ic" />
                <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
                  <b>{cliente.nome}</b>
                  {!item && !rascunho?.cliente && <button type="button" className="btn ghost sm" onClick={() => setCliente(null)}>Alterar</button>}
                </div>
              </div>
            ) : (
              <BuscaSelect
                label="Cliente do retorno"
                placeholder="Digite o nome, o documento ou o telefone"
                buscar={buscarClientesCadastro}
                recentes={RECENTES_CLIENTE}
                render={(p, q) => <PessoaSugerida nome={p.nome} documento={p.documento_formatado} q={q} />}
                onPick={(p) => setCliente({ id: p.id, nome: p.nome })}
              />
            )}
          </Field>
        )}
        <div className="ag-dois">
          <Field label="Dia" req error={erros.inicio}>
            <Input type="date" value={dia} onChange={(e) => setDia(e.target.value)} data-testid="agenda-dia" />
          </Field>
          <Field como="div" label="Data e horário">
            <label className="ag-sw" style={{ minHeight: 36 }}>
              <span>O dia todo</span>
              <input type="checkbox" checked={diaTodo} onChange={(e) => setDiaTodo(e.target.checked)} data-testid="agenda-dia-todo" />
            </label>
          </Field>
        </div>
        {!diaTodo && (
          <div className="ag-dois">
            <Field label="Início">
              <Input type="time" value={horaIni} onChange={(e) => setHoraIni(e.target.value)} data-testid="agenda-hora" />
            </Field>
            <Field label="Fim (opcional)" error={erros.fim}>
              <Input type="time" value={horaFim} onChange={(e) => setHoraFim(e.target.value)} />
            </Field>
          </div>
        )}
        {(tipo === "compromisso" || tipo === "retorno") && (
          <Field label="Local">
            <input value={local} onChange={(e) => setLocal(e.target.value)} maxLength={160} />
          </Field>
        )}
        <Field label="Detalhes (opcional)">
          <textarea value={descricao} onChange={(e) => setDescricao(e.target.value)} maxLength={2000} rows={3} />
        </Field>
        <Field como="div" label="Repetir" error={erros.repetir}>
          <div className="ag-chips" role="group" aria-label="Repetir">
            {REPETIR.map((o) => (
              <button type="button" key={o.v} aria-pressed={rep.freq === o.v} data-testid={`agenda-repetir-${o.v || "nao"}`}
                onClick={() => mudaRep({ freq: o.v, dias: o.v === "WEEKLY" && !rep.dias.length ? [COD_DIA[diaSemana(dia)]!] : rep.dias })}>{o.r}</button>
            ))}
          </div>
        </Field>
        {rep.freq && (
          <div className="ag-rep" data-testid="agenda-repetir-opcoes">
            <div className="ag-dois">
              <Field label="A cada">
                <InputInteiro min={1} max={99} vazio={1} value={rep.intervalo} onChange={(n) => mudaRep({ intervalo: n ?? 1 })} data-testid="agenda-repetir-intervalo" />
              </Field>
              <Field label="Unidade"><span className="ag-rep-un">{UNIDADE[rep.freq]}</span></Field>
            </div>
            {rep.freq === "WEEKLY" && (
              <div className="ag-chips" role="group" aria-label="Dias da semana">
                {COD_DIA.map((c, i) => <button type="button" key={c} aria-pressed={rep.dias.includes(c)} onClick={() => setDiaSemana(c)} data-testid={`agenda-repetir-dia-${c}`}>{DOW[i]}</button>)}
              </div>
            )}
            {rep.freq === "MONTHLY" && (
              <div className="ag-chips" role="group" aria-label="Dia do mês">
                {([["dia", `No dia ${diaDaMensal(rep, dia) || ""}`], ["ultimo", "Último dia"], ["util", "Último dia útil"]] as const).map(([v, r]) => (
                  <button type="button" key={v} aria-pressed={rep.mensal === v} onClick={() => mudaRep({ mensal: v })} data-testid={`agenda-repetir-mensal-${v}`}>{r}</button>
                ))}
              </div>
            )}
            <Field como="div" label="Termina">
              <div className="ag-chips" role="group" aria-label="Termina">
                {([["nunca", "Nunca"], ["ate", "Em uma data"], ["vezes", "Após"]] as const).map(([v, r]) => (
                  <button type="button" key={v} aria-pressed={rep.fim === v} onClick={() => mudaRep({ fim: v })} data-testid={`agenda-repetir-fim-${v}`}>{r}</button>
                ))}
              </div>
            </Field>
            {rep.fim === "ate" && <input type="date" value={rep.ate} min={dia} onChange={(e) => mudaRep({ ate: e.target.value })} aria-label="Repetir até" data-testid="agenda-repetir-ate" />}
            {rep.fim === "vezes" && (
              <div className="ag-dois">
                <InputInteiro min={1} max={999} vazio={1} value={rep.vezes} onChange={(n) => mudaRep({ vezes: n ?? 1 })} aria-label="Número de vezes" data-testid="agenda-repetir-vezes" />
                <span className="ag-rep-un">vezes</span>
              </div>
            )}
          </div>
        )}
        {equipeLiberada && (tipo === "tarefa" || tipo === "retorno") && comEquipe && (
          <Field como="div" label="Atribuir a" error={erros.atribuir_a ?? erros.participantes}>
            <SeletorEquipe pessoas={pessoas} valor={atribuido} onChange={setAtribuido} unico rotulo="Atribuir a" />
            <ErroOpcoes q={pessoasQ} oque="as pessoas da equipe" />
          </Field>
        )}
        {equipeLiberada && tipo === "compromisso" && comEquipe && (
          <Field como="div" label="Convidar" error={erros.convidados ?? erros.participantes}>
            <SeletorEquipe pessoas={pessoas} valor={convidados} onChange={setConvidados} rotulo="Convidar" />
            <ErroOpcoes q={pessoasQ} oque="as pessoas da equipe" />
            {convidados.length > 0 && me?.user_id && <Ocupacao dia={dia} ids={[me.user_id, ...convidados]} nomes={{ ...nomes, [me.user_id]: "Você" }} />}
          </Field>
        )}
        <Field como="div" label="Aviso no sino">
          <div className="ag-chips" role="group" aria-label="Aviso">
            {LEMBRETES.map((l) => (
              <button type="button" key={l.v} aria-pressed={lembrete === l.v} onClick={() => setLembrete(l.v)}>{l.r}</button>
            ))}
          </div>
        </Field>
        <label className="ag-sw">
          <span><b>Avisar também por e-mail</b><small>No mesmo horário do aviso no sino</small></span>
          <input type="checkbox" checked={email} onChange={(e) => setEmail(e.target.checked)} />
        </label>
        <label className="ag-sw">
          <span><b>Privado</b><small>A equipe vê apenas «Ocupado», sem título nem detalhes</small></span>
          <input type="checkbox" checked={privado} onChange={(e) => setPrivado(e.target.checked)} />
        </label>
      </form>
    </Modal>
    <EscopoModal aberto={perguntaEscopo} titulo="Alterar item que se repete" acao="Salvar" descSoEsta="Somente esta data: altera apenas o título e o horário. Descrição, local, aviso, cliente, privacidade e repetição são mantidos." carregando={grava.isPending} onFechar={() => setPerguntaEscopo(false)} onEscolher={(e) => grava.mutate(e)} />
    </>
  );
}

/** Detalhe do item (gaveta no computador, folha no toque). */
export function DetalheItem({ item, onFechar, onEditar }: { item: Item | null; onFechar: () => void; onEditar: (it: Item) => void }) {
  const toast = useToast();
  const can = useCan();
  const nav = useNavigate();
  const recarregar = useRecarregarAgenda();
  const [resultado, setResultado] = useState("");
  const [concluindo, setConcluindo] = useState(false);
  const [confirmaExcluir, setConfirmaExcluir] = useState(false);
  const [perguntaExcluir, setPerguntaExcluir] = useState(false);
  // zera o estado só ao trocar de item (a chave do item compara pelo conteúdo)
  useReiniciarAoTrocar(item ? chaveItem(item) : "", () => { setResultado(""); setConcluindo(false); setConfirmaExcluir(false); setPerguntaExcluir(false); });
  const cam = item ? camadaDe(item.camada) : camadaDe("meus");
  const proprio = !!item && item.camada === "meus" && !item.somente_leitura;
  const pode = can("agenda.editar") && proprio;
  // Tarefa atribuída a mim: concluo e reabro, mas só o dono altera e exclui.
  const podeConcluir = pode || (can("agenda.editar") && !!item?.pode_concluir);
  const falha = (e: unknown) => toast((e as Error).message || "Não foi possível concluir.", "erro");

  const concluir = useMutation({
    mutationFn: () => api.call(api.client.POST("/agenda/itens/{id}/concluir", { params: { path: { id: item!.id } }, body: { resultado, ocorrencia: item!.ocorrencia || undefined } })),
    onSuccess: () => { recarregar(); toast("Concluído"); onFechar(); },
    onError: falha,
  });
  const reabrir = useMutation({
    mutationFn: () => api.call(api.client.POST("/agenda/itens/{id}/reabrir", { params: { path: { id: item!.id }, query: { ocorrencia: item!.ocorrencia || undefined } } })),
    onSuccess: () => { recarregar(); toast("Reaberto"); onFechar(); },
    onError: falha,
  });
  const excluir = useMutation({
    mutationFn: (escopo?: Escopo) => api.call(api.client.DELETE("/agenda/itens/{id}", { params: { path: { id: item!.id }, query: escopo ? { escopo, ocorrencia: item!.ocorrencia } : {} } })),
    onSuccess: async () => { await recarregar(); toast("Item excluído"); setPerguntaExcluir(false); onFechar(); },
    onError: falha,
  });
  const soneca = useMutation({
    mutationFn: (minutos: number) => api.call(api.client.POST("/agenda/itens/{id}/soneca", { params: { path: { id: item!.id } }, body: { minutos } })),
    onSuccess: () => { recarregar(); toast("Aviso adiado"); },
    onError: falha,
  });
  const Ic = item ? iconeDoItem(item) : CalendarBlank;
  const abrir = () => {
    if (!item?.link) return;
    onFechar();
    nav({ to: item.link as "/" });
  };
  return (
    <Drawer open={!!item} onClose={onFechar} label="Detalhe do item da agenda">
      {item && (
        <div data-testid="agenda-detalhe" style={{ display: "flex", flexDirection: "column", minHeight: 0, flex: 1 }}>
          <header className="drawer-head ag-det-alto">
            <div className="row1">
              <span className="ag-tag" style={{ ["--lc" as string]: cam.cor }}><Ic />{nomeDoTipo(item)}</span>
              {item.atrasado && <span className="status s-cancel">Atrasado</span>}
              {item.concluido && <span className="status s-ok">Concluído</span>}
              <span className="tools"><button className="ag-icon" onClick={onFechar} aria-label="Fechar"><X className="ic" /></button></span>
            </div>
            <h2 style={{ marginTop: 10 }}>{item.titulo}</h2>
          </header>
          <div className="drawer-body">
            <div className="ag-det">
              <div className="ag-kv"><Clock className="ic" /><div>{diaLongo(item.dia)}<small>{quandoTexto(item)}</small></div></div>
              {item.repetir && <div className="ag-kv" data-testid="agenda-detalhe-repete"><Repeat className="ic" /><div>{descreveRegra(item.repetir)}</div></div>}
              {item.local && <div className="ag-kv"><MapPin className="ic" /><div>{item.local}</div></div>}
              {item.pessoa_nome && <div className="ag-kv"><User className="ic" /><div>{item.pessoa_nome}<small>Cliente</small></div></div>}
              {item.camada !== "meus" && item.subtitulo && <div className="ag-kv"><CalendarBlank className="ic" /><div>{item.subtitulo}{item.quantidade > 1 && item.total && <small>{item.quantidade} registros · R$ {n2(item.total)}</small>}</div></div>}
              {item.dono_nome && item.camada === "meus" && <div className="ag-kv"><User className="ic" /><div>{item.dono_nome}<small>{item.visibilidade === "privado" ? "Privado" : "Visível para a equipe"}</small></div></div>}
              {item.descricao && <div className="ag-kv"><PencilSimple className="ic" /><div style={{ whiteSpace: "pre-wrap" }}>{item.descricao}</div></div>}
              {item.resultado && <div className="ag-kv"><Check className="ic" /><div>{item.resultado}<small>Resultado</small></div></div>}
              {item.lembretes.length > 0 && !item.concluido && <div className="ag-kv"><Bell className="ic" /><div>{item.lembretes.map((l) => `${l.canal === "email" ? "E-mail" : "Sino"} ${l.antes_min === 0 ? "no horário" : l.antes_min >= 1440 ? `${l.antes_min / 1440} dia antes` : l.antes_min >= 60 ? `${l.antes_min / 60} h antes` : `${l.antes_min} min antes`}`).join(" · ")}</div></div>}
              <Participantes item={item} />
              {item.ocupado && <div className="ag-kv"><Lock className="ic" /><div>Item privado: apenas o horário é exibido.</div></div>}
              {item.camada !== "meus" && <p className="muted" style={{ margin: 0, fontSize: 12.5 }}>Item do sistema, somente leitura. A data é alterada no registro de origem.</p>}
              {item.meu_papel && <RespostaConvite item={item} onResposta={onFechar} />}
              {podeConcluir && (item.tipo === "tarefa" || item.tipo === "retorno") && !item.concluido && concluindo && (
                <Field label={item.tipo === "retorno" ? "Como foi o retorno? (opcional)" : "Observação (opcional)"}>
                  <input value={resultado} onChange={(e) => setResultado(e.target.value)} maxLength={500} placeholder={item.tipo === "retorno" ? "Ligou, não atendeu, pediu orçamento…" : ""} data-testid="agenda-resultado" autoFocus />
                </Field>
              )}
              {pode && !item.concluido && item.inicio && (
                <div>
                  <div className="muted" style={{ fontSize: 12, marginBottom: 6 }}>Adiar o aviso</div>
                  <div className="ag-chips">
                    {[10, 30, 60].map((m) => <button type="button" key={m} onClick={() => soneca.mutate(m)}>{m === 60 ? "1 h" : `${m} min`}</button>)}
                  </div>
                </div>
              )}
            </div>
          </div>
          <footer className="drawer-foot" style={{ flexWrap: "wrap" }}>
            {item.link && item.camada !== "meus" && <button className="btn primary" onClick={abrir} data-testid="agenda-abrir-origem"><ArrowSquareOut className="ic" />Abrir registro</button>}
            {item.link && item.camada === "meus" && item.origem_tipo === "pedido" && item.origem_id && (
              <button className="btn" onClick={() => { onFechar(); nav({ to: `/vendas/${item.origem_id}` as "/" }); }}><ArrowSquareOut className="ic" />Abrir origem</button>
            )}
            {item.camada === "meus" && item.origem_link && (
              <button className="btn" onClick={() => { onFechar(); nav({ to: item.origem_link as "/" }); }} data-testid="agenda-ver-origem"><ArrowSquareOut className="ic" />Ver origem</button>
            )}
            {podeConcluir && (item.tipo === "tarefa" || item.tipo === "retorno") && !item.concluido && (
              <Button className="btn primary" carregando={concluir.isPending} onClick={() => (concluindo ? concluir.mutate() : setConcluindo(true))} data-testid="agenda-concluir"><Check className="ic" />{concluindo ? "Confirmar" : "Concluir"}</Button>
            )}
            {podeConcluir && item.concluido && <Button className="btn" carregando={reabrir.isPending} onClick={() => reabrir.mutate()}>Reabrir</Button>}
            {pode && <button className="btn" onClick={() => onEditar(item)} data-testid="agenda-editar"><PencilSimple className="ic" />Editar</button>}
            {pode && !confirmaExcluir && <button className="btn danger" onClick={() => (item.repetir ? setPerguntaExcluir(true) : setConfirmaExcluir(true))} data-testid="agenda-excluir"><Trash className="ic" />Excluir</button>}
            {pode && confirmaExcluir && <Button className="btn danger" carregando={excluir.isPending} onClick={() => excluir.mutate(undefined)} data-testid="agenda-excluir-sim">Confirmar exclusão</Button>}
          </footer>
          <EscopoModal aberto={perguntaExcluir} titulo="Excluir item que se repete" acao="Excluir" perigo carregando={excluir.isPending} onFechar={() => setPerguntaExcluir(false)} onEscolher={(e) => excluir.mutate(e)} />
        </div>
      )}
    </Drawer>
  );
}
