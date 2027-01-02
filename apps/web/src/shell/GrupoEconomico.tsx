import { msgErroSimples } from "../lib/erro";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../lib/session";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../ui/ErroCarregar";
import { Button, Field, Input, Modal, Select, Spinner, useToast } from "../ui/ui";

const msg = (e: unknown) => msgErroSimples(e, "Não foi possível concluir. Tente novamente.");

/**
 * Gestão do grupo econômico (EMP-02), só para administradores: criar outra empresa, convidar uma empresa que já existe (código de uso
 * único), aceitar o convite recebido e revogar o acesso de quem é membro desta empresa. Chunk à parte, aberto pelo menu da conta.
 */
export default function GrupoEconomico({ onClose }: { onClose: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const visao = useQuery({ queryKey: ["grupo-economico"], queryFn: () => api.call(api.client.GET("/grupo-economico")) });
  const grupos = useQuery({ queryKey: ["grupos-acesso-grupo"], queryFn: () => api.call(api.client.GET("/grupos-acesso")) });
  const opcoes = (grupos.data ?? []).map((g) => ({ value: g.id, label: g.nome }));
  const [empresa, setEmpresa] = useState("");
  const [grupoConvite, setGrupoConvite] = useState("");
  const [codigoGerado, setCodigoGerado] = useState("");
  const [codigo, setCodigo] = useState("");
  const [grupoAceite, setGrupoAceite] = useState("");
  const [erro, setErro] = useState("");
  const visaoFalhou = estadoDaLista(visao, false) === "erro"; // UX-32: a falha não vira «Você tem uma empresa»
  const atualizar = () => qc.invalidateQueries({ queryKey: ["grupo-economico"] }).then(() => qc.invalidateQueries({ queryKey: ["empresas-grupo"] })).then(() => qc.invalidateQueries({ queryKey: ["me"] }));

  const criar = useMutation({
    mutationFn: () => api.call(api.client.POST("/grupo-economico/empresas", { body: { empresa } })),
    onSuccess: (e) => (setEmpresa(""), setErro(""), toast(`Empresa ${e.nome} criada. Troque para ela no topo.`), atualizar()),
    onError: (e) => setErro(msg(e)),
  });
  const convidar = useMutation({
    mutationFn: () => api.call(api.client.POST("/grupo-economico/convites", { body: { grupo_acesso_id: grupoConvite } })),
    onSuccess: (c) => (setCodigoGerado(c.codigo), setErro(""), atualizar()),
    onError: (e) => setErro(msg(e)),
  });
  const aceitar = useMutation({
    mutationFn: () => api.call(api.client.POST("/grupo-economico/convites/aceitar", { body: { codigo: codigo.trim(), grupo_acesso_id: grupoAceite } })),
    onSuccess: () => (setCodigo(""), setErro(""), toast("Convite aceito. As empresas agora estão no mesmo grupo."), atualizar()),
    onError: (e) => setErro(msg(e)),
  });
  const revogar = useMutation({
    mutationFn: (id: string) => api.call(api.client.POST("/grupo-economico/vinculos/{id}/revogar", { params: { path: { id } } })),
    onSuccess: () => (toast("Acesso revogado."), atualizar()),
    onError: (e) => setErro(msg(e)),
  });

  return (
    <Modal open onClose={onClose} title="Grupo econômico" wide footer={<button className="btn ghost" type="button" onClick={onClose}>Fechar</button>}>
      {visao.isLoading ? <Spinner /> : (
        <div className="stack" data-testid="grupo-economico">
          {erro && <div role="alert" className="form-erro">{erro}</div>}
          <section>
            <h3>Suas empresas</h3>
            {visaoFalhou && <ErroCarregar q={visao} compacto titulo="Não foi possível carregar o grupo econômico" />}
            {!visaoFalhou && <ul>{(visao.data?.empresas ?? []).map((e) => <li key={e.tenant_id}>{e.nome}{e.atual ? " (atual)" : ""}</li>)}</ul>}
            {!visaoFalhou && (visao.data?.empresas.length ?? 0) < 2 && <small>Você tem uma empresa. Crie outra ou convide uma que já existe para alternar entre elas sem novo login.</small>}
          </section>
          <section>
            <h3>Criar outra empresa</h3>
            <Field label="Nome da empresa"><Input value={empresa} onChange={(e) => setEmpresa(e.target.value)} maxLength={120} data-testid="grupo-nova-empresa" /></Field>
            <Button carregando={criar.isPending} disabled={empresa.trim().length < 2} onClick={() => criar.mutate()} type="button">Criar empresa</Button>
          </section>
          <section>
            <h3>Convidar uma empresa existente</h3>
            <Field label="Grupo de acesso da pessoa convidada, nesta empresa"><Select options={opcoes} placeholder="Selecione" value={grupoConvite} onChange={(e) => setGrupoConvite(e.target.value)} /></Field>
            <ErroOpcoes q={grupos} oque="os grupos de acesso" />
            <Button carregando={convidar.isPending} disabled={!grupoConvite} onClick={() => convidar.mutate()} type="button">Gerar código</Button>
            {codigoGerado && <p>Entregue este código ao administrador da outra empresa (válido por 7 dias e exibido apenas desta vez): <code data-testid="grupo-codigo">{codigoGerado}</code></p>}
          </section>
          <section>
            <h3>Aceitar um convite</h3>
            <Field label="Código recebido"><Input value={codigo} onChange={(e) => setCodigo(e.target.value)} autoComplete="off" /></Field>
            <Field label="Grupo de acesso de quem convidou, nesta empresa"><Select options={opcoes} placeholder="Selecione" value={grupoAceite} onChange={(e) => setGrupoAceite(e.target.value)} /></Field>
            <ErroOpcoes q={grupos} oque="os grupos de acesso" />
            <Button carregando={aceitar.isPending} disabled={codigo.trim().length < 8 || !grupoAceite} onClick={() => aceitar.mutate()} type="button">Aceitar convite</Button>
          </section>
          <section>
            <h3>Usuários do grupo com acesso a esta empresa</h3>
            {!visaoFalhou && <ul>
              {(visao.data?.vinculos ?? []).map((v) => (
                <li key={v.id}>
                  {v.nome} {v.membro ? "(membro do grupo)" : "(conta desta empresa)"} {v.ativo ? "" : "(revogado)"}
                  {v.membro && v.ativo && <button className="btn ghost" type="button" onClick={() => revogar.mutate(v.id)}>Revogar</button>}
                </li>
              ))}
            </ul>}
          </section>
        </div>
      )}
    </Modal>
  );
}
