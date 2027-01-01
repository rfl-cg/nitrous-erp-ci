import type { Schemas } from "@nitrous/api-client";
import { Printer } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { agendarImpressao, imprimirComLink, imprimirDocumento } from "../../lib/documentos";
import { api, useCan } from "../../lib/session";
import { Spinner, useToast, ThAcoes } from "../../ui/ui";
import { ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { qtd } from "../../lib/numeros";
import { CelulaProduto } from "../../ui/LinhaProduto";
import "./vendas.css";
import "./cupom.css";
import "./lista-separacao.css";

type Lista = Schemas["ListaSeparacaoEntrega"];
type Produto = Lista["produtos"][number];
type Parada = Lista["paradas"][number];

/** `seBloqueada` (UX-40): passe `avisoPopupBloqueado(toast)` para avisar e ficar na tela. */
export const abrirListaSeparacao = (cargaId: string, formato: "a4" | "termico" = "a4", seBloqueada?: () => void) => imprimirDocumento(`/imprimir/separacao?id=${cargaId}&formato=${formato}`, undefined, seBloqueada);

/**
 * Lista de separação da carga (ENT-04): itens de todas as vendas somados por produto e as paradas na ordem de carregar
 * (a última parada entra primeiro no carro). A4 ou térmica 80 mm (?formato=termico). Marcar usa a separação que já existe.
 */
export function ListaSeparacao() {
  const q = new URLSearchParams(location.search);
  const id = q.get("id") ?? "";
  const termico = q.get("formato") === "termico";
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const r = useQuery({
    queryKey: ["/entregas", id, "lista-separacao"],
    enabled: !!id,
    queryFn: () => api.call(api.client.GET("/entregas/{id}/lista-separacao", { params: { path: { id } } })),
  });
  // Caixa controlada: o que a pessoa marcou vale até a releitura chegar. O estado local entra no próprio evento (o React não
  // desmarca a caixa ao fim do clique); o «pendente» da mutação só chega depois, e a caixa piscava de volta ao valor antigo.
  const [marcados, setMarcados] = useState<Record<string, boolean>>({});
  const marcar = useMutation({
    mutationFn: (itens: { id: string; separado: string }[]) => api.call(api.client.PUT("/entregas/{id}/separacao", { params: { path: { id } }, body: { itens } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["/entregas"] }), // devolvida: o onSettled só roda depois da releitura
    onError: (e: Error) => toast(e.message || "Não foi possível marcar.", "erro"),
    onSettled: () => setMarcados({}),
  });
  const impresso = useRef(false); // imprime só na primeira carga: marcar um item refaz a leitura e não deve reabrir a impressão
  useEffect(() => {
    if (!r.data || impresso.current) return;
    impresso.current = true;
    agendarImpressao();
  }, [r.data]);
  if (r.isLoading) return <Spinner />;
  if (erroDoDetalhe(r)) return <ErroCarregar q={r} oque="a lista de separação" />;
  const l = r.data;
  if (!l) return <div className="empty">Carga não encontrada.</div>;
  const aberta = (l.status === "separando" || l.status === "pronta") && can("vendas.entregas.criar|vendas.entregas.editar");
  const chaveProduto = (p: Produto) => `${p.item_id}${p.variacao}${p.unidade}`;
  const marcarProduto = (p: Produto) => {
    setMarcados((m) => ({ ...m, [chaveProduto(p)]: !p.completo }));
    marcar.mutate(p.linhas.map((x) => ({ id: x.id, separado: p.completo ? "0" : x.quantidade })));
  };
  const marcarParada = (p: Parada) => marcar.mutate(p.itens.map((x) => ({ id: x.id, separado: p.completo ? "0" : x.quantidade })));
  const barra = (
    <div className="doc-bar">
      <button className="btn primary" onClick={imprimirComLink}>
        <Printer className="ic" />
        Imprimir
      </button>
    </div>
  );
  const titulo = `Separação · carga nº ${l.numero}`;
  const cab = (
    <>
      <b>{titulo}</b>
      <div>{l.loja_nome} · {l.entregador_nome}</div>
    </>
  );
  if (termico)
    return (
      <div className="pub">
        {barra}
        <div className="cupom lsep-termico" data-testid="lista-separacao">
          <div className="c">{cab}</div>
          <hr />
          <div className="c"><b>JUNTAR POR PRODUTO</b></div>
          {l.produtos.map((p) => (
            <div key={`${p.item_id}${p.variacao}${p.unidade}`} className="l">
              <span>{p.localizacao ? `[${p.localizacao}] ` : ""}{p.nome}{p.variacao ? ` (${p.variacao})` : ""}</span>
              <b>{qtd(p.quantidade)} {p.unidade}</b>
            </div>
          ))}
          <hr />
          <div className="c"><b>CARREGAR NESTA ORDEM</b></div>
          {l.paradas.map((p) => (
            <div key={p.parada_id}>
              <div><b>Parada {p.ordem}</b> · venda {p.numero_venda}</div>
              <div>{p.cliente_nome}</div>
              {p.itens.map((it) => (
                <div key={it.id} className="l"><span>[{Number(it.separado) >= Number(it.quantidade) ? "x" : " "}] {it.localizacao ? `[${it.localizacao}] ` : ""}{it.nome}</span><span>{qtd(it.quantidade)} {it.unidade}</span></div>
              ))}
              <hr />
            </div>
          ))}
        </div>
      </div>
    );
  return (
    <div className="pub">
      {barra}
      <div className="doc lsep" data-testid="lista-separacao">
        <div className="cab"><h2>{titulo}</h2><small>{l.loja_nome} · entregador {l.entregador_nome}{l.completa ? " · tudo separado" : ""}</small></div>
        <h3>Produtos da carga</h3>
        <table aria-label="Produtos da carga">
          <thead><tr>{aberta && <ThAcoes className="no-print" style={{ width: 36 }} rotulo="Selecionar" />}<th>Produto</th><th className="r">Qtd.</th><th>Un.</th><th className="r">Separado</th><th>Paradas</th></tr></thead>
          <tbody>
            {l.produtos.map((p) => (
              <tr key={chaveProduto(p)} data-testid="lista-produto">
                {aberta && <td className="no-print"><input type="checkbox" checked={marcados[chaveProduto(p)] ?? p.completo} disabled={marcar.isPending} onChange={() => marcarProduto(p)} aria-label={`Separado: ${p.nome}`} /></td>}
                <td><CelulaProduto foto={p.foto_id}>{p.nome}{p.variacao ? ` · ${p.variacao}` : ""}{p.codigo_barras && <small className="lsep-cod"> {p.codigo_barras}</small>}{p.localizacao && <small className="lsep-cod" data-testid="localizacao"> · {p.localizacao}</small>}</CelulaProduto></td>
                <td className="r"><b>{qtd(p.quantidade)}</b></td>
                <td>{p.unidade}</td>
                <td className="r">{qtd(p.separado)}</td>
                <td>{p.linhas.map((x) => x.ordem).join(", ")}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <h3>Paradas: carregar da última para a primeira</h3>
        {l.paradas.map((p) => (
          <section key={p.parada_id} className="lsep-parada" data-testid="lista-parada">
            <div className="lsep-parada-t">
              <b>Parada {p.ordem} · {p.cliente_nome}</b>
              <small>venda nº {p.numero_venda}{p.endereco ? ` · ${p.endereco}` : ""}</small>
              {aberta && <button className="btn sm no-print" disabled={marcar.isPending} onClick={() => marcarParada(p)}>{p.completo ? "Desmarcar a parada" : "Marcar a parada como separada"}</button>}
            </div>
            <table aria-label={`Parada ${p.ordem} · ${p.cliente_nome}`}>
              <thead><tr><th><span className="sr-only">Separado</span></th><th>Produto</th><th className="r">Quantidade</th></tr></thead>
              <tbody>
                {p.itens.map((it) => (
                  <tr key={it.id}>
                    <td style={{ width: 24 }}>{Number(it.separado) >= Number(it.quantidade) ? "☑" : "☐"}</td>
                    <td><CelulaProduto foto={it.foto_id}>{it.nome}{it.variacao ? ` · ${it.variacao}` : ""}{it.localizacao && <small className="lsep-cod"> · {it.localizacao}</small>}</CelulaProduto></td>
                    <td className="r"><b>{qtd(it.quantidade)}</b> {it.unidade}</td>
                  </tr>
                ))}
                {p.itens.length === 0 && <tr><td>Só serviço: nada a separar.</td></tr>}
              </tbody>
            </table>
          </section>
        ))}
        {l.entregues.length > 0 && (
          <>
            <h3>Já entregues (fora do que falta carregar)</h3>
            <ul className="lsep-feitas" data-testid="lista-entregues">
              {l.entregues.map((p) => <li key={p.parada_id}>Parada {p.ordem} · {p.cliente_nome} · venda nº {p.numero_venda}</li>)}
            </ul>
          </>
        )}
      </div>
    </div>
  );
}
