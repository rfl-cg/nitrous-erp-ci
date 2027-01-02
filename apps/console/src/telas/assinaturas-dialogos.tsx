import { useState, type ReactNode } from "react";
import { decimalApi } from "@nitrous/numeros";
import { get, post, put } from "../api";
import { brl } from "../format";
import type { EmpresasPagina } from "../tipos";
import { useCarga, useDebounce, useToast } from "../ui";
import { Campo, ModalForm, Texto, type Erros } from "./planos-form";
import { usePlanos } from "./planos";
import type { Assinatura, Fatura, Regua } from "./assinaturas.tipos";

// CD-32: toda ação que muda cobrança pede o motivo e o código do aplicativo autenticador. Uma janela só para todas.

export const dinheiro = (v?: string) => (v ? brl(Number(v)) : "—");

type Prova = { motivo: string; codigo_autenticador: string };

function ModalCobranca({ enviar, depois, fechar, ...resto }: {
  id: string; titulo: string; texto?: ReactNode; botao: string; perigo?: boolean; fechar: () => void;
  children?: (erros: Erros) => ReactNode; depois?: (erros: Erros) => ReactNode; enviar: (p: Prova) => Promise<void>;
}) {
  const [codigo, setCodigo] = useState("");
  return (
    <ModalForm {...resto} fechar={fechar} aviso="A ação é registrada na auditoria."
      enviar={(motivo) => enviar({ motivo, codigo_autenticador: codigo })}
      depois={(e) => (
        <>
          {depois?.(e)}
          <Texto nome="codigo_autenticador" rotulo="Código do aplicativo autenticador" erros={e} valor={codigo} mudar={setCodigo} inputMode="numeric" autoComplete="one-time-code" maxLength={12} inteiro />
        </>
      )} />
  );
}

export type AcaoCobranca =
  | { tipo: "avulsa"; empresa?: { id: string; nome: string } }
  | { tipo: "desconto" | "cortesia" | "plano" | "conferir"; a: Assinatura }
  | { tipo: "reenviar" | "cancelar" | "estornar"; empresa: string; fatura: Pick<Fatura, "id" | "valor" | "estornado"> }
  | { tipo: "regua"; regua: Regua };

export function DialogoCobranca({ acao, fechar, feito }: { acao: AcaoCobranca; fechar: () => void; feito: () => void }) {
  switch (acao.tipo) {
    case "avulsa": return <NovaCobranca inicial={acao.empresa} fechar={fechar} feito={feito} />;
    case "desconto": return <Desconto a={acao.a} fechar={fechar} feito={feito} />;
    case "cortesia": return <Cortesia a={acao.a} fechar={fechar} feito={feito} />;
    case "plano": return <TrocaPlano a={acao.a} fechar={fechar} feito={feito} />;
    case "conferir": return <Conferir a={acao.a} fechar={fechar} feito={feito} />;
    case "regua": return <EditarRegua regua={acao.regua} fechar={fechar} feito={feito} />;
    case "estornar": return <Estornar empresa={acao.empresa} fatura={acao.fatura} fechar={fechar} feito={feito} />;
    default: return <AcaoSimples tipo={acao.tipo} empresa={acao.empresa} fatura={acao.fatura} fechar={fechar} feito={feito} />;
  }
}

type Fim = { fechar: () => void; feito: () => void };

function useConcluir({ fechar, feito }: Fim) {
  const toast = useToast();
  return (msg: string) => {
    toast(msg);
    feito();
    fechar();
  };
}

function NovaCobranca({ inicial, ...fim }: { inicial?: { id: string; nome: string } } & Fim) {
  const concluir = useConcluir(fim);
  const [empresa, setEmpresa] = useState(inicial?.id ?? "");
  const [busca, setBusca] = useState("");
  const q = useDebounce(busca, 300);
  const c = useCarga(() => (inicial ? Promise.resolve(undefined) : get<EmpresasPagina>(`/plataforma/empresas?por_pagina=50&q=${encodeURIComponent(q)}`)), [q]);
  const [valor, setValor] = useState("");
  const [vencimento, setVencimento] = useState("");
  const [descricao, setDescricao] = useState("");
  return (
    <ModalCobranca id="cob-avulsa" titulo="Nova cobrança avulsa" botao="Criar cobrança" fechar={fim.fechar}
      texto={inicial ? `Cobrança única para ${inicial.nome}. Não altera a mensalidade.` : "Cobrança única para uma empresa com assinatura. Não altera a mensalidade."}
      enviar={async (p) => {
        await post("/plataforma/faturas", { ...p, empresa, valor: decimalApi(valor), vencimento, descricao });
        concluir("Cobrança criada.");
      }}>
      {(e) => (
        <>
          {inicial ? null : (
            <>
              <Texto nome="busca" rotulo="Buscar empresa" erros={e} valor={busca} mudar={setBusca} type="search" inteiro />
              <Campo nome="empresa" rotulo="Empresa" erros={e} inteiro>
                {(p) => (
                  <select className="sel" value={empresa} onChange={(ev) => setEmpresa(ev.target.value)} {...p}>
                    <option value="">Selecione a empresa</option>
                    {c.dados?.itens.map((x) => <option key={x.id} value={x.id}>{x.nome}</option>)}
                  </select>
                )}
              </Campo>
            </>
          )}
          <Texto nome="valor" rotulo="Valor (R$)" erros={e} valor={valor} mudar={setValor} inputMode="decimal" />
          <Texto nome="vencimento" rotulo="Vencimento" erros={e} valor={vencimento} mudar={setVencimento} type="date" />
          <Texto nome="descricao" rotulo="Descrição na fatura" erros={e} valor={descricao} mudar={setDescricao} maxLength={200} inteiro />
        </>
      )}
    </ModalCobranca>
  );
}

function Desconto({ a, ...fim }: { a: Assinatura } & Fim) {
  const concluir = useConcluir(fim);
  const [percentual, setPercentual] = useState(a.desconto_percentual ?? "");
  const [valor, setValor] = useState(a.desconto_valor ?? "");
  const [ate, setAte] = useState(a.desconto_ate ?? "");
  return (
    <ModalCobranca id="cob-desconto" titulo="Desconto na mensalidade" botao="Salvar desconto" fechar={fim.fechar}
      texto={`${a.linha.empresa}: vale para as próximas faturas. Informe percentual ou valor; deixe os dois em branco para retirar o desconto.`}
      enviar={async (p) => {
        await post(`/plataforma/assinaturas/${a.linha.empresa_id}/desconto`, { ...p, percentual: percentual ? decimalApi(percentual) : "", valor: valor ? decimalApi(valor) : "", ate });
        concluir("Desconto atualizado.");
      }}>
      {(e) => (
        <>
          <Texto nome="percentual" rotulo="Desconto (%)" erros={e} valor={percentual} mudar={setPercentual} inputMode="decimal" />
          <Texto nome="valor" rotulo="Desconto (R$)" erros={e} valor={valor} mudar={setValor} inputMode="decimal" />
          <Texto nome="ate" rotulo="Último dia do desconto" erros={e} valor={ate} mudar={setAte} type="date" dica="Em branco: sem prazo." inteiro />
        </>
      )}
    </ModalCobranca>
  );
}

function Cortesia({ a, ...fim }: { a: Assinatura } & Fim) {
  const concluir = useConcluir(fim);
  const s = useCarga(() => get<{ itens: { codigo: string; nome: string; ativo: boolean }[] }>("/plataforma/servicos"), []);
  const [servico, setServico] = useState("*");
  const [ate, setAte] = useState("");
  return (
    <ModalCobranca id="cob-cortesia" titulo="Conceder cortesia" botao="Conceder cortesia" fechar={fim.fechar}
      texto={`${a.linha.empresa}: a cortesia usa a liberação manual de serviços.`}
      enviar={async (p) => {
        await post(`/plataforma/assinaturas/${a.linha.empresa_id}/cortesia`, { ...p, servico, ate });
        concluir("Cortesia concedida.");
      }}>
      {(e) => (
        <>
          <Campo nome="servico" rotulo="Serviço liberado" erros={e} dica={servico === "*" ? "Com todos os serviços, a empresa fica isenta e as mensalidades em aberto são canceladas." : "A liberação de um serviço não reduz o valor da mensalidade."} inteiro>
            {(p) => (
              <select className="sel" value={servico} onChange={(ev) => setServico(ev.target.value)} {...p}>
                <option value="*">Todos os serviços</option>
                {s.dados?.itens.filter((x) => x.ativo).map((x) => <option key={x.codigo} value={x.codigo}>{x.nome}</option>)}
              </select>
            )}
          </Campo>
          <Texto nome="ate" rotulo="Último dia da cortesia" erros={e} valor={ate} mudar={setAte} type="date" dica="Em branco: sem prazo." inteiro />
        </>
      )}
    </ModalCobranca>
  );
}

function TrocaPlano({ a, ...fim }: { a: Assinatura } & Fim) {
  const concluir = useConcluir(fim);
  const { ativos } = usePlanos();
  const [plano, setPlano] = useState("");
  return (
    <ModalCobranca id="cob-plano" titulo="Alterar plano da empresa" botao="Alterar plano" fechar={fim.fechar}
      texto={`${a.linha.empresa}: altera os serviços e os limites. O valor contratado da mensalidade não muda, e o próximo pagamento pode restabelecer o plano da assinatura.`}
      enviar={async (p) => {
        await post(`/plataforma/assinaturas/${a.linha.empresa_id}/plano`, { ...p, plano });
        concluir("Plano alterado.");
      }}>
      {(e) => (
        <Campo nome="plano" rotulo="Novo plano" erros={e} inteiro>
          {(p) => (
            <select className="sel" value={plano} onChange={(ev) => setPlano(ev.target.value)} {...p}>
              <option value="">Selecione o plano</option>
              {ativos.filter((x) => x.codigo !== a.linha.plano).map((x) => <option key={x.codigo} value={x.codigo}>{x.nome}</option>)}
            </select>
          )}
        </Campo>
      )}
    </ModalCobranca>
  );
}

function Conferir({ a, ...fim }: { a: Assinatura } & Fim) {
  const concluir = useConcluir(fim);
  return (
    <ModalCobranca id="cob-conferir" titulo="Conferir faturas no provedor" botao="Conferir" fechar={fim.fechar}
      texto={`${a.linha.empresa}: compara as faturas com o provedor de pagamento e corrige o que estiver diferente.`}
      enviar={async (p) => {
        const r = await post<{ conferidas: number; corrigidas: number; sem_resposta: number }>(`/plataforma/assinaturas/${a.linha.empresa_id}/conferir`, p);
        concluir(`Faturas conferidas: ${r.conferidas}. Corrigidas: ${r.corrigidas}. Sem resposta: ${r.sem_resposta}.`);
      }} />
  );
}

function AcaoSimples({ tipo, empresa, fatura, ...fim }: { tipo: "reenviar" | "cancelar"; empresa: string; fatura: { id: string; valor: string } } & Fim) {
  const concluir = useConcluir(fim);
  const reenviar = tipo === "reenviar";
  return (
    <ModalCobranca id={`cob-${tipo}`} titulo={reenviar ? "Reenviar a cobrança" : "Cancelar a fatura"} botao={reenviar ? "Reenviar cobrança" : "Cancelar fatura"} perigo={!reenviar} fechar={fim.fechar}
      texto={reenviar ? `${empresa}: envia novamente o aviso da fatura de ${dinheiro(fatura.valor)}.` : `${empresa}: a fatura de ${dinheiro(fatura.valor)} deixa de ser cobrada.`}
      enviar={async (p) => {
        await post(`/plataforma/faturas/${fatura.id}/${tipo}`, p);
        concluir(reenviar ? "Cobrança reenviada." : "Fatura cancelada.");
      }} />
  );
}

function Estornar({ empresa, fatura, ...fim }: { empresa: string; fatura: { id: string; valor: string; estornado: string } } & Fim) {
  const concluir = useConcluir(fim);
  const [valor, setValor] = useState("");
  return (
    <ModalCobranca id="cob-estornar" titulo="Estornar pagamento" botao="Estornar" perigo fechar={fim.fechar}
      texto={`${empresa}: fatura de ${dinheiro(fatura.valor)}${Number(fatura.estornado) > 0 ? `, com ${dinheiro(fatura.estornado)} já estornados` : ""}.`}
      enviar={async (p) => {
        const r = await post<{ concluido: boolean; endereco?: string }>(`/plataforma/faturas/${fatura.id}/estornar`, { ...p, valor: valor ? decimalApi(valor) : "" });
        concluir(r.concluido ? "Estorno concluído." : r.endereco ? "Estorno solicitado. O pagador informa a conta na página do boleto." : "Estorno solicitado. A confirmação chega do provedor.");
      }}>
      {(e) => <Texto nome="valor" rotulo="Valor do estorno (R$)" erros={e} valor={valor} mudar={setValor} inputMode="decimal" dica="Em branco: valor total." inteiro />}
    </ModalCobranca>
  );
}

function EditarRegua({ regua, ...fim }: { regua: Regua } & Fim) {
  const concluir = useConcluir(fim);
  const [antes, setAntes] = useState(String(regua.aviso_antes_dias));
  const [depois, setDepois] = useState(String(regua.aviso_depois_dias));
  const [restringir, setRestringir] = useState(String(regua.restringir_dias));
  return (
    <ModalCobranca id="cob-regua" titulo="Alterar a régua de cobrança" botao="Salvar régua" fechar={fim.fechar}
      enviar={async (p) => {
        await put("/plataforma/cobranca/regua", { ...p, aviso_antes_dias: Number(antes), aviso_depois_dias: Number(depois), restringir_dias: Number(restringir) });
        concluir("Régua atualizada.");
      }}>
      {(e) => (
        <>
          <Texto nome="aviso_antes_dias" rotulo="Aviso antes do vencimento (dias)" erros={e} valor={antes} mudar={setAntes} inputMode="numeric" />
          <Texto nome="aviso_depois_dias" rotulo="Aviso após o vencimento (dias)" erros={e} valor={depois} mudar={setDepois} inputMode="numeric" />
          <Texto nome="restringir_dias" rotulo="Somente consulta após (dias)" erros={e} valor={restringir} mudar={setRestringir} inputMode="numeric" dica="Mínimo de 5 dias." />
        </>
      )}
    </ModalCobranca>
  );
}
