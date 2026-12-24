import { ehSemPermissao, msgErroSimples } from "../lib/erro";
import { type paths } from "@nitrous/api-client";
import { DownloadSimple, Paperclip, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef } from "react";
import { dataBR } from "../lib/format";
import { tamanhoArquivo } from "../lib/numeros";
import { api } from "../lib/session";
import { useAvisarFalha } from "./useAvisarFalha";
import { useBaixarArquivo, type ClienteBaixar } from "./useBaixarArquivo";
import { useToast } from "./ui";

type EntidadeAnexo = NonNullable<paths["/anexos"]["get"]["parameters"]["query"]>["entidade"];

/** Lista dos anexos de um registro (entidade + id). A chave é compartilhada por todas as telas que mostram anexos. */
export function useAnexos(entidade: EntidadeAnexo, id: string, ligado = true) {
  return useQuery({ queryKey: ["anexos", entidade, id], enabled: ligado, queryFn: () => api.call(api.client.GET("/anexos", { params: { query: { entidade, entidade_id: id } } })) });
}

/**
 * De onde vêm os anexos quando não é a API genérica da sessão da pessoa: a lista já veio na resposta de quem chama, e o envio e o
 * download são rotas próprias (o portal do contador). Quem usa a fonte não exclui.
 */
export type FonteAnexos = {
  itens: { id: string; nome: string; tamanho: number; criado_em: string }[];
  enviar: (arquivo: File) => Promise<unknown>;
  caminho: (id: string) => string;
  cliente: ClienteBaixar;
  atualizar: () => unknown;
};

/**
 * Anexos de um registro: listar, enviar, baixar e excluir (API genérica `/anexos`).
 * Um só componente para pessoa, pedido, compra etc. (regra 8). `variante` só muda a aparência:
 * "tabela" (área de soltar + tabela) ou "cartao" (título, botão e lista curta).
 * `podeEditar` libera enviar e excluir; `podeEnviar` (padrão: igual a `podeEditar`) só controla o envio.
 * `podeEnviar` existe para preservar o comportamento antigo da ficha de pessoa (regra 11): a área de envio aparece mesmo sem permissão de editar.
 * No toque (celular e tablet), `.anexos` leva alvos de 44 px (mobile.css); a tabela rola por dentro do `.table-wrap`.
 */
export function Anexos({ entidade, id, podeEditar, podeEnviar = podeEditar, vazio = "Nenhum anexo.", variante = "tabela", fonte }: { entidade: EntidadeAnexo; id: string; podeEditar: boolean; podeEnviar?: boolean; vazio?: string; variante?: "tabela" | "cartao"; fonte?: FonteAnexos }) {
  const qc = useQueryClient();
  const toast = useToast();
  const arquivo = useRef<HTMLInputElement>(null);
  const anexos = useAnexos(entidade, id, !fonte);
  const lista = fonte ? fonte.itens : (anexos.data ?? []);
  const atualizar = () => (fonte ? fonte.atualizar() : qc.invalidateQueries({ queryKey: ["anexos", entidade, id] }));
  const enviar = async (files: FileList | null) => {
    for (const f of Array.from(files ?? [])) {
      try {
        if (fonte) await fonte.enviar(f);
        else await api.upload(`/anexos?entidade=${entidade}&entidade_id=${id}`, f);
        toast(variante === "cartao" ? "Anexo enviado" : `${f.name} anexado`);
      } catch (e) {
        toast(msgErroSimples(e, variante === "cartao" ? "Não foi possível enviar o anexo." : "Não foi possível anexar."), "erro");
      }
    }
    atualizar();
  };
  const { baixar: baixarArquivo } = useBaixarArquivo({ cliente: fonte?.cliente }); // ROB-86: trava o 2.º clique, avisa «Preparando…» e mostra o erro
  const baixar = (aid: string) => baixarArquivo(fonte ? fonte.caminho(aid) : `/anexos/${aid}`, { falha: "Não foi possível baixar o anexo." });
  const avisarFalha = useAvisarFalha();
  const excluir = avisarFalha(async (aid: string) => {
    await api.call(api.client.DELETE("/anexos/{id}", { params: { path: { id: aid } } }));
    atualizar();
  }, "Não foi possível excluir o anexo.");

  // 403 na lista (sem a permissão da etapa do registro, SEG-15): mensagem discreta no lugar do cartão, sem toast.
  if (ehSemPermissao(anexos.error))
    return variante === "cartao" ? <small className="muted">Você não tem acesso aos anexos {entidade === "pedido" ? "desta venda" : "deste registro"}.</small> : <p className="muted small">Você não tem acesso aos anexos {entidade === "pedido" ? "desta venda" : "deste registro"}.</p>;

  if (variante === "cartao")
    return (
      <>
        <div style={{ display: "flex", alignItems: "center" }}>
          <small className="muted">Anexos</small>
          {podeEnviar && (
            <>
              <button className="btn ghost" style={{ marginLeft: "auto", height: 28 }} onClick={() => arquivo.current?.click()}>
                <Paperclip className="ic" />
                Adicionar anexo
              </button>
              <input ref={arquivo} type="file" hidden onChange={(e) => enviar(e.target.files)} aria-label="Arquivo do anexo" />
            </>
          )}
        </div>
        {lista.length === 0 ? (
          <small className="muted">{vazio}</small>
        ) : (
          <ul className="mini-list">
            {lista.map((a) => (
              <li key={a.id}>
                <button className="btn ghost" style={{ height: 26 }} onClick={() => baixar(a.id)}>
                  {a.nome}
                </button>
                {podeEditar && (
                  <button className="icon-btn rm" aria-label={`Excluir ${a.nome}`} onClick={() => excluir(a.id)}>
                    <Trash className="ic" />
                  </button>
                )}
              </li>
            ))}
          </ul>
        )}
      </>
    );

  return (
    <div className="anexos">
      {podeEnviar && (
        <label className="drop" style={{ minHeight: 80, marginBottom: 12 }}>
          <Paperclip className="ic" />
          <div>
            <b>Anexar arquivos</b>
            <small>Até {entidade === "funcionario" ? 10 : 5} MB cada</small>
          </div>
          <input type="file" multiple hidden onChange={(e) => enviar(e.target.files)} data-testid="anexar" />
        </label>
      )}
      {lista.length === 0 ? (
        <p className="muted small">{vazio}</p>
      ) : (
        <div className="table-wrap">
          <table aria-label="Anexos">
            <tbody>
              {lista.map((a) => (
                <tr key={a.id}>
                  <td>{a.nome}</td>
                  <td className="muted num">{tamanhoArquivo(a.tamanho)}</td>
                  <td className="muted num">{dataBR(a.criado_em)}</td>
                  <td className="r">
                    <button className="icon-btn" aria-label="Baixar" onClick={() => baixar(a.id)}>
                      <DownloadSimple className="ic" />
                    </button>
                    {podeEditar && (
                      <button className="icon-btn rm" aria-label="Excluir anexo" onClick={() => excluir(a.id)}>
                        <Trash className="ic" />
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
