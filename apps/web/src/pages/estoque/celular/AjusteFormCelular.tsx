// Novo ajuste de estoque no celular (CEL-12): entrada ou saída, busca com câmera/código, Stepper por produto,
// lote (entrada e saída), motivo de perda, frete, observações e folha de confirmação mostrando o que vai mudar no saldo.
import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useId, useRef, useState } from "react";
import { msgCampos, msgFixa } from "../../../lib/erro";
import { brl } from "../../../lib/format";
import { cabecalhoIdempotencia, useIntencao } from "../../../lib/idempotencia";
import { buscarItens } from "../../../lib/listas-apoio";
import { apiNum, comUnidade, n2, parseNum, qtd, virgula } from "../../../lib/numeros";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { api, useMe } from "../../../lib/session";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroOpcoes } from "../../../ui/ErroCarregar";
import { LinhaProduto } from "../../../ui/LinhaProduto";
import { useConfirm, useToast } from "../../../ui/ui";
import { useAcaoUnica } from "../../../ui/useAcaoUnica";
import { Stepper } from "../../campo/Stepper";
import { corpoLinhasQtd, custoDoItem, type LinhaQtd } from "../comum";
import { CamposLote, EscolherLote, loteVazio, resumoLotes } from "../loteComum";
import { BuscaProdutoEstoque, FolhaLeitorCodigo, textoCusto, useRolarAoTopo } from "./comum-celular";
import "./estoque-celular.css";

export default function AjusteFormCelular() {
  useRolarAoTopo();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const { confirm, node: confirmNode } = useConfirm();
  const [tocou, setTocou] = useState(false);
  const saida = useSaidaSegura(tocou);
  const [tipo, setTipo] = useState<"entrada" | "saida">("entrada");
  const [linhas, setLinhas] = useState<LinhaQtd[]>([]);
  const [frete, setFrete] = useState("");
  const [obs, setObs] = useState("");
  const [motivo, setMotivo] = useState("");
  const [correcaoIntegridade, setCorrecaoIntegridade] = useState(false);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [leitorAberto, setLeitorAberto] = useState(false);
  const [escolhendoLote, setEscolhendoLote] = useState<number | null>(null);
  const [confirmando, setConfirmando] = useState(false);
  const intencao = useIntencao();
  const buscaRef = useRef<HTMLDivElement>(null);

  const idFrete = useId();
  const idMotivo = useId();
  const idObs = useId();

  const loja = me.data?.loja_atual?.id;
  const motivos = useQuery({ queryKey: ["motivos-perda-estoque"], queryFn: () => api.call(api.client.GET("/motivos-perda-estoque")), retry: false });
  // erro-silencioso: o «nº» no subtítulo é apenas prévia; o formulário funciona sem ele
  const num = useQuery({ queryKey: ["numeracao"], queryFn: () => api.call(api.client.GET("/estoque/numeracao")), retry: false });

  const adicionar = async (id: string, qtdInicial = "1") => {
    const dup = linhas.findIndex((l) => l.item_id === id);
    if (dup >= 0) {
      setLinhas((ls) =>
        ls.map((l, i) => (i === dup ? { ...l, quantidade: virgula(String((parseNum(l.quantidade) || 0) + 1)), lotes_saida: undefined } : l)),
      );
      return;
    }
    const p = await custoDoItem(id, "ajuste");
    if (p.possui_variacoes) {
      toast("Selecione a variação do produto (busque pelo nome da variação).", "erro");
      return;
    }
    const saldo = p.lojas.find((l) => l.loja_id === loja)?.atual ?? "0";
    setLinhas((ls) => [
      ...ls,
      {
        item_id: p.id,
        foto_id: p.foto_id,
        nome: p.nome,
        codigo: p.codigo,
        unidade: p.unidade_sigla,
        saldo,
        quantidade: qtdInicial,
        custo: p.custo_final ?? "",
        controla_lote: p.controla_lote,
        validade_obrigatoria: p.validade_obrigatoria,
      },
    ]);
  };

  useEffect(() => {
    const q = new URLSearchParams(location.search);
    const item = q.get("item");
    if (item && q.get("integridade") === "1") setCorrecaoIntegridade(true);
    if (item && q.get("tipo") === "saida") setTipo("saida");
    if (item && q.get("obs")) setObs(q.get("obs")!.slice(0, 2000));
    const qParam = q.get("qtd") ?? "";
    if (item && loja) {
      adicionar(item, /^\d+([.,]\d{1,3})?$/.test(qParam) ? qParam : "1").catch((e) =>
        toast(msgFixa(e, "Não foi possível carregar o item do link. Selecione o item na lista."), "erro"),
      );
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- lê o link uma vez quando a loja fica pronta
  }, [loja]);

  const trocarTipo = async (t: "entrada" | "saida") => {
    if (t === tipo) return;
    if (linhas.length && !(await confirm("Alterar o tipo do ajuste?", "A lista de produtos será limpa.", "Alterar e limpar"))) return;
    setTocou(true);
    setTipo(t);
    setMotivo("");
    setLinhas([]);
  };

  const patchLinha = (i: number, p: Partial<LinhaQtd>) =>
    setLinhas((ls) => ls.map((l, j) => (j === i ? { ...l, ...p } : l)));

  const alterarQtd = (i: number, n: number) => {
    setTocou(true);
    if (n <= 0) {
      setLinhas((ls) => ls.filter((_, j) => j !== i));
      return;
    }
    patchLinha(i, { quantidade: virgula(String(n)), lotes_saida: undefined });
  };

  const lerCodigo = async (codigo: string) => {
    try {
      const achados = await buscarItens(codigo, "produto");
      const exato = achados.find((s) => s.codigo_barras === codigo || s.codigo === codigo) ?? achados[0];
      if (!exato) {
        toast(`Produto não encontrado para o código «${codigo}».`, "erro");
        return;
      }
      setTocou(true);
      await adicionar(exato.id);
    } catch {
      toast("Não foi possível consultar o código agora.", "erro");
    }
  };

  const saldoDepois = (l: LinhaQtd) => (parseNum(l.saldo) || 0) + (tipo === "entrada" ? 1 : -1) * (parseNum(l.quantidade) || 0);
  const unidades = linhas.reduce((s, l) => s + (parseNum(l.quantidade) || 0), 0);
  const totalItens = linhas.reduce((s, l) => s + (parseNum(l.quantidade) || 0) * (parseNum(l.custo) || 0), 0);
  const total = totalItens + (parseNum(frete) || 0);
  const temSemCusto = linhas.some((l) => l.custo === "");

  const { executar: salvar, ocupado: salvando } = useAcaoUnica(async () => {
    setErros({});
    try {
      const itensCorpo = corpoLinhasQtd(linhas, tipo);
      const a =
        tipo === "saida" && motivo
          ? await api.call(api.client.POST("/ajustes-estoque/perdas", { body: { motivo_id: motivo, observacoes: obs, itens: itensCorpo } }))
          : await (async () => {
              const body = {
                tipo,
                frete: apiNum(frete),
                observacoes: obs,
                itens: itensCorpo,
                ...(correcaoIntegridade && !motivo ? { correcao_integridade: true } : {}),
              };
              return intencao(body, (chave) =>
                api.call(api.client.POST("/ajustes-estoque", { params: { header: cabecalhoIdempotencia(chave) }, body })),
              );
            })();
      void qc.invalidateQueries({ queryKey: ["ajustes"] });
      void qc.invalidateQueries({ queryKey: ["ajustes-cel"] });
      void qc.invalidateQueries({ queryKey: ["posicao"] });
      void qc.invalidateQueries({ queryKey: ["movimentacoes-estoque-cel"] });
      toast(`Ajuste nº ${a.numero} salvo · estoque atualizado`);
      setConfirmando(false);
      saida.liberar();
      void nav({ to: "/estoque/ajustes" });
    } catch (e) {
      setConfirmando(false);
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro");
      } else toast("Não foi possível salvar agora.", "erro");
    }
  });

  const falta =
    linhas.length === 0
      ? { texto: "Adicione um produto", ir: () => buscaRef.current?.scrollIntoView({ behavior: "smooth", block: "center" }) }
      : linhas.some((l) => !(parseNum(l.quantidade) > 0))
        ? { texto: "Informe a quantidade", ir: () => buscaRef.current?.scrollIntoView({ behavior: "smooth", block: "center" }) }
        : null;

  const alvoLote = escolhendoLote !== null ? linhas[escolhendoLote] : undefined;
  const nomeMotivo = (motivos.data ?? []).find((m) => m.id === motivo)?.nome;

  return (
    <div className="est-cel" onInput={() => setTocou(true)}>
      {saida.node}
      {confirmNode}
      <Tela
        nome="estoque-ajuste-novo"
        topo={
          <Topo
            titulo={num.data ? `Novo ajuste · nº ${num.data.ajustes + 1}` : "Novo ajuste"}
            subtitulo={me.data?.loja_atual?.nome}
            aoVoltar={() => void nav({ to: "/estoque/ajustes" })}
          />
        }
        rodape={
          <RodapeTarefa
            resumo={{
              rotulo: `${linhas.length} ${linhas.length === 1 ? "produto" : "produtos"}`,
              valor: temSemCusto ? `${qtd(unidades)} ${unidades === 1 ? "unidade" : "unidades"}` : brl(total),
            }}
            acao={{
              rotulo: "Revisar e salvar",
              falta,
              aoTocar: () => setConfirmando(true),
              testid: "salvar-ajuste",
            }}
          />
        }
      >
        <Secao titulo="Tipo do ajuste">
          <Pilulas
            rotulo="Movimentação"
            valor={tipo}
            aoEscolher={(v) => void trocarTipo(v as "entrada" | "saida")}
            opcoes={[
              { valor: "entrada", rotulo: "Entrada" },
              { valor: "saida", rotulo: "Saída" },
            ]}
          />
          <p className="est-mudo">
            {tipo === "entrada" ? "Soma ao saldo de estoque da loja atual." : "Retira do saldo de estoque da loja atual."}
          </p>
        </Secao>

        <div ref={buscaRef}>
          <BuscaProdutoEstoque
            placeholder="Adicionar produto por nome ou código"
            aoEscolher={(s) => {
              setTocou(true);
              void adicionar(s.id);
            }}
            aoLerCodigo={() => setLeitorAberto(true)}
          />
        </div>
        {erros.itens && <p className="est-erro" role="alert">{erros.itens}</p>}

        {linhas.length > 0 && (
          <Secao titulo="Produtos">
            <div className="cel-cartao">
              <ul className="lp-lista" aria-label="Itens do ajuste">
                {linhas.map((l, i) => {
                  const qNum = parseNum(l.quantidade) || 0;
                  const dep = saldoDepois(l);
                  return (
                    <LinhaProduto
                      key={l.item_id}
                      foto={l.foto_id}
                      nome={l.nome}
                      secundaria={l.codigo}
                      colunas={[
                        { titulo: "Saldo atual", valor: comUnidade(qtd(l.saldo), l.unidade) },
                        { titulo: "Saldo depois", valor: comUnidade(qtd(dep), l.unidade), tom: dep < 0 ? "perigo" : undefined },
                        l.custo !== "" ? { titulo: "Custo", valor: textoCusto(l.custo) } : false,
                      ]}
                      controle={
                        <Stepper
                          lixeira
                          nome={l.nome}
                          unidade={l.unidade}
                          valor={qNum}
                          onMenos={() => alterarQtd(i, Math.max(0, qNum - 1))}
                          onMais={() => alterarQtd(i, qNum + 1)}
                          onDigitar={(n) => alterarQtd(i, n)}
                        />
                      }
                    >
                      {erros[`itens.${i}.quantidade`] && <p className="est-erro">{erros[`itens.${i}.quantidade`]}</p>}
                      {tipo === "entrada" && l.controla_lote && (
                        <div className="est-lote-bloco">
                          <CamposLote
                            nome={l.nome}
                            valor={l.lote ?? loteVazio()}
                            onChange={(v) => patchLinha(i, { lote: v })}
                            obrigatorioValidade={l.validade_obrigatoria !== false}
                            erros={{ lote: erros[`itens.${i}.lote`], validade: erros[`itens.${i}.validade`], fabricacao: erros[`itens.${i}.fabricacao`] }}
                          />
                        </div>
                      )}
                      {tipo === "saida" && l.controla_lote && (
                        <div className="est-lote-bloco">
                          <button type="button" className="est-lote-bt" onClick={() => setEscolhendoLote(i)} data-testid="escolher-lote">
                            {l.lotes_saida?.length ? `Lote: ${resumoLotes(l.lotes_saida)}` : "Lote: automático (vence primeiro) · Selecionar"}
                          </button>
                        </div>
                      )}
                    </LinhaProduto>
                  );
                })}
              </ul>
            </div>
          </Secao>
        )}

        <Secao titulo="Detalhes e motivo">
          <div className="cel-cartao est-cartao">
            {tipo === "saida" && <ErroOpcoes q={motivos} oque="os motivos de perda" />}
            {tipo === "saida" && (motivos.data ?? []).length > 0 && (
              <div className="est-campo">
                <label htmlFor={idMotivo}>Motivo da perda (opcional)</label>
                <select id={idMotivo} value={motivo} onChange={(e) => { setTocou(true); setMotivo(e.target.value); }}>
                  <option value="">Ajuste comum, sem motivo</option>
                  {(motivos.data ?? []).map((m) => (
                    <option key={m.id} value={m.id}>
                      {m.nome}
                    </option>
                  ))}
                </select>
                <span className="est-campo-ajuda">Registra a saída como perda (quebra, vencimento, furto). O frete não se aplica a perdas.</span>
                {erros.motivo_id && <span className="est-erro">{erros.motivo_id}</span>}
              </div>
            )}
            <div className="est-campo">
              <label htmlFor={idFrete}>Valor do frete (R$)</label>
              <input
                id={idFrete}
                inputMode="decimal"
                value={frete}
                onChange={(e) => setFrete(e.target.value)}
                onBlur={(e) => e.target.value && setFrete(n2(e.target.value))}
                placeholder="0,00"
              />
              {erros.frete && <span className="est-erro">{erros.frete}</span>}
            </div>
            <div className="est-campo">
              <label htmlFor={idObs}>Observações</label>
              <textarea id={idObs} rows={3} value={obs} onChange={(e) => setObs(e.target.value)} placeholder="Ex.: contagem de inventário ou avaria" />
            </div>
            <dl className="est-totais">
              <div className="est-total-linha">
                <dt>Valor total</dt>
                <dd data-testid="total-ajuste">{temSemCusto ? "Sem custo" : brl(total)}</dd>
              </div>
            </dl>
          </div>
        </Secao>
      </Tela>

      <FolhaLeitorCodigo aberta={leitorAberto} aoFechar={() => setLeitorAberto(false)} aoLer={lerCodigo} />

      {alvoLote && escolhendoLote !== null && (
        <EscolherLote
          open
          onClose={() => setEscolhendoLote(null)}
          itemId={alvoLote.item_id}
          nome={alvoLote.nome}
          quantidade={alvoLote.quantidade}
          uso="saida"
          inicial={alvoLote.lotes_saida}
          onUsar={(ls) => patchLinha(escolhendoLote, { lotes_saida: ls })}
        />
      )}

      {/* Confirmação que explica exatamente o que vai mudar no saldo */}
      <Folha
        aberta={confirmando}
        titulo="Confirmar ajuste de estoque"
        onFechar={() => setConfirmando(false)}
        testid="folha-confirmar-ajuste"
        rodape={
          <RodapeTarefa
            secundaria={{ rotulo: "Voltar", aoTocar: () => setConfirmando(false) }}
            acao={{
              rotulo: "Confirmar ajuste",
              rotuloCarregando: "Salvando…",
              carregando: salvando,
              aoTocar: salvar,
              testid: "confirmar-ajuste",
            }}
          />
        }
      >
        <div className="est-filtros">
          <p className="est-mudo">
            {tipo === "entrada" ? "Entrada" : nomeMotivo ? `Saída como perda (${nomeMotivo})` : "Saída"} na loja{" "}
            <strong>{me.data?.loja_atual?.nome}</strong>. O saldo de cada produto será atualizado imediatamente:
          </p>
          <div className="cel-cartao">
            <ul className="lp-lista" aria-label="Resumo das alterações de saldo">
              {linhas.map((l) => {
                const dep = saldoDepois(l);
                return (
                  <LinhaProduto
                    key={l.item_id}
                    foto={l.foto_id}
                    nome={l.nome}
                    colunas={[
                      {
                        titulo: tipo === "entrada" ? "Entrada" : "Saída",
                        valor: `${tipo === "entrada" ? "+" : "−"}${comUnidade(qtd(l.quantidade), l.unidade)}`,
                        tom: tipo === "entrada" ? "ok" : "perigo",
                      },
                      { titulo: "Saldo atual", valor: comUnidade(qtd(l.saldo), l.unidade) },
                      { titulo: "Saldo novo", valor: comUnidade(qtd(dep), l.unidade), tom: dep < 0 ? "perigo" : undefined },
                    ]}
                  />
                );
              })}
            </ul>
          </div>
          {!temSemCusto && (
            <dl className="est-totais">
              <div className="est-total-linha">
                <dt>Valor total</dt>
                <dd>{brl(total)}</dd>
              </div>
            </dl>
          )}
        </div>
      </Folha>
    </div>
  );
}
