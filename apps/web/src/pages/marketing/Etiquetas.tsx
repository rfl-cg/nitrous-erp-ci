import { X } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, useCan } from "../../lib/session";
import { Field, Input, Select, useToast } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import "./marketing.css";

// Um alvo de etiquetas (cliente ou produto): o painel e as chamadas são os mesmos; só mudam as rotas, as permissões e os textos.
type EtiquetaLinha = { id: string; nome: string; cor?: string };
type Alvo = {
  chave: string; // prefixo das chaves de cache
  permEditar: string;
  rotulo: string; // «Etiquetas» / «Tags»
  um: string; // «etiqueta» / «tag»
  comCor: boolean;
  catalogo: (busca: string) => Promise<{ items: EtiquetaLinha[] }>;
  doAlvo: (id: string) => Promise<EtiquetaLinha[]>;
  vincular: (id: string, ids: string[]) => Promise<EtiquetaLinha[]>;
  salvar: (idEtiqueta: string, nome: string, cor: string) => Promise<unknown>;
  excluir: (idEtiqueta: string) => Promise<unknown>;
  invalidar: string[][]; // listas que mostram as etiquetas
};

const alvoCliente: Alvo = {
  chave: "clientes", permEditar: "cadastros.clientes.editar", rotulo: "Etiquetas", um: "etiqueta", comCor: false,
  catalogo: (busca) => api.call(api.client.GET("/clientes/etiquetas", { params: { query: { per_page: 500, q: busca } } })),
  doAlvo: (id) => api.call(api.client.GET("/clientes/{id}/etiquetas", { params: { path: { id } } })),
  vincular: (id, etiquetas) => api.call(api.client.PUT("/clientes/{id}/etiquetas", { params: { path: { id } }, body: { etiquetas } })),
  salvar: (id, nome) => id
    ? api.call(api.client.PUT("/clientes/etiquetas/{id}", { params: { path: { id } }, body: { nome } }))
    : api.call(api.client.POST("/clientes/etiquetas", { body: { nome } })),
  excluir: (id) => api.call(api.client.DELETE("/clientes/etiquetas/{id}", { params: { path: { id } } })),
  invalidar: [["clientes", "lista"]],
};

export const alvoProduto: Alvo = {
  chave: "produtos", permEditar: "itens.produtos.editar", rotulo: "Tags", um: "tag", comCor: true,
  catalogo: (busca) => api.call(api.client.GET("/produtos/tags", { params: { query: { per_page: 500, q: busca } } })),
  doAlvo: (id) => api.call(api.client.GET("/produtos/{id}/tags", { params: { path: { id } } })),
  vincular: (id, tags) => api.call(api.client.PUT("/produtos/{id}/tags", { params: { path: { id } }, body: { tags } })),
  salvar: (id, nome, cor) => id
    ? api.call(api.client.PUT("/produtos/tags/{id}", { params: { path: { id } }, body: { nome, cor } }))
    : api.call(api.client.POST("/produtos/tags", { body: { nome, cor } })),
  excluir: (id) => api.call(api.client.DELETE("/produtos/tags/{id}", { params: { path: { id } } })),
  invalidar: [["produtos"]],
};

export function useEtiquetas(habilitado: boolean, busca = "") {
  return useEtiquetasAlvo(alvoCliente, habilitado, busca);
}

export function useTagsProduto(habilitado: boolean, busca = "") {
  return useEtiquetasAlvo(alvoProduto, habilitado, busca);
}

function useEtiquetasAlvo(alvo: Alvo, habilitado: boolean, busca: string) {
  return useQuery({ queryKey: [`etiquetas-${alvo.chave}`, busca], enabled: habilitado, queryFn: () => alvo.catalogo(busca) });
}

export function EtiquetasCliente({ id }: { id: string }) {
  return <EtiquetasDoAlvo alvo={alvoCliente} id={id} />;
}

export function TagsProduto({ id }: { id: string }) {
  return <EtiquetasDoAlvo alvo={alvoProduto} id={id} />;
}

function EtiquetasDoAlvo({ alvo, id }: { alvo: Alvo; id: string }) {
  const pode = useCan();
  const editar = pode(alvo.permEditar);
  const toast = useToast();
  const qc = useQueryClient();
  const [busca, setBusca] = useState("");
  const [nome, setNome] = useState("");
  const [cor, setCor] = useState("");
  const [idEditar, setIdEditar] = useState("");
  const [confirmar, setConfirmar] = useState(false);
  const catalogo = useEtiquetasAlvo(alvo, editar, busca);
  const key = [`${alvo.chave}-etiquetas-do-alvo`, id];
  const atual = useQuery({ queryKey: key, queryFn: () => alvo.doAlvo(id) });
  const itens = atual.data ?? [];
  const ops = catalogo.data?.items ?? [];
  const textoErro = (erro: Error) => toast(erro.message, "erro");
  const invalidarListas = () => alvo.invalidar.forEach((queryKey) => void qc.invalidateQueries({ queryKey }));
  const vincular = useMutation({
    mutationFn: (ids: string[]) => alvo.vincular(id, ids),
    onSuccess: (v) => {
      qc.setQueryData(key, v);
      invalidarListas();
    },
    onError: textoErro,
  });
  const gravar = useMutation({
    mutationFn: (acao: "salvar" | "excluir") => acao === "excluir" ? alvo.excluir(idEditar) : alvo.salvar(idEditar, nome, cor),
    onSuccess: () => {
      setNome("");
      setCor("");
      setIdEditar("");
      setConfirmar(false);
      void qc.invalidateQueries({ queryKey: [`etiquetas-${alvo.chave}`] });
      void qc.invalidateQueries({ queryKey: [`${alvo.chave}-etiquetas-do-alvo`] });
      invalidarListas();
    },
    onError: textoErro,
  });
  const editarEtiqueta = (e?: EtiquetaLinha) => {
    setIdEditar(e?.id ?? "");
    setNome(e?.nome ?? "");
    setCor(e?.cor ?? "");
    setConfirmar(false);
  };
  const um = alvo.um;
  return <fieldset className="mk-panel">
    <legend>{alvo.rotulo}</legend>
    {estadoDaLista(atual, false) === "erro" && <ErroCarregar q={atual} oque={`as ${alvo.rotulo.toLowerCase()}`} />}
    <AvisoAtualizar q={atual} />
    {!itens.length && atual.isSuccess && <p>Nenhuma {um} vinculada.</p>}
    <div className="mk-fields">{itens.map((item) => <span key={item.id} className="mk-check" style={item.cor ? { borderColor: item.cor } : undefined}>
      {item.nome}
      {editar && <button type="button" className="btn ghost" aria-label={`Remover ${um} ${item.nome}`} disabled={vincular.isPending}
        onClick={() => vincular.mutate(itens.filter((i) => i.id !== item.id).map((i) => i.id))}><X className="ic sm" aria-hidden="true" /></button>}
    </span>)}</div>
    {editar && <div className="mk-fields">
      <Field label={`Buscar ${alvo.rotulo.toLowerCase()}`}><Input value={busca} onChange={(e) => setBusca(e.target.value)} /></Field>
      <Field label={`Vincular ${um}`}><Select value="" onChange={(e) => {
        if (e.target.value) vincular.mutate([...itens.map((i) => i.id), e.target.value]);
      }} disabled={!atual.isSuccess || vincular.isPending} placeholder="Selecione"
      options={ops.filter((e) => !itens.some((i) => i.id === e.id)).map((e) => ({ value: e.id, label: e.nome }))} /></Field>
    </div>}
    {editar && <details>
      <summary>Gerenciar {alvo.rotulo.toLowerCase()}</summary>
      <div className="mk-fields">
        <Field label={`${um === "tag" ? "Tag" : "Etiqueta"} para editar`}><Select value={idEditar} onChange={(e) => editarEtiqueta(ops.find((i) => i.id === e.target.value))}
          placeholder={um === "tag" ? "Nova tag" : "Nova etiqueta"} options={ops.map((e) => ({ value: e.id, label: e.nome }))} /></Field>
        <Field label={`Nome da ${um}`}><Input value={nome} maxLength={80} onChange={(e) => setNome(e.target.value)} /></Field>
        {alvo.comCor && <Field label="Cor (opcional)"><Input type="color" value={cor || "#888888"} onChange={(e) => setCor(e.target.value)} /></Field>}
        <button type="button" className="btn" disabled={gravar.isPending || !nome.trim()} onClick={() => gravar.mutate("salvar")}>{idEditar ? "Renomear" : `Criar ${um}`}</button>
        {idEditar && <button type="button" className="btn" disabled={gravar.isPending} onClick={() => confirmar ? gravar.mutate("excluir") : setConfirmar(true)}>
          {confirmar ? `Confirmar exclusão da ${um}` : `Excluir ${um}`}
        </button>}
      </div>
      <ErroOpcoes q={catalogo} oque={`as ${alvo.rotulo.toLowerCase()}`} compacto />
    </details>}
  </fieldset>;
}
