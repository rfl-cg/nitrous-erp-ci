import { useState } from "react";
import { get } from "../api";
import { num } from "../format";
import { Card, Chip, Estado, Vazio, useCarga } from "../ui";
import { ArquivarPlano, DuplicarPlano, EditarDias, EditarPlano, EditarServico, emReais as preco, ExcluirPlano, RealinharPlano } from "./planos-dialogos";
import { CadastroPlanosCard } from "./cadastro-planos";
import { ServicosBloqueioCard } from "./servicos-bloqueio";
import { SimularPreco } from "./planos-simulacao";
import { useFocoDepois } from "./planos-form";
import type { Catalogo, Plano, Servico, Servicos } from "./planos.tipos";
import "./planos.css";
import { useAcesso } from "../acesso";

// EMP-04: os planos vêm do catálogo da plataforma; estes nomes só valem até ele carregar. Um hook só para as telas «Empresas» e «Custos».
const PLANO_PADRAO: Record<string, string> = { essencial: "Essencial", pro: "Pro", plus: "Plus" };
export function usePlanos() {
  const { ve } = useAcesso(); // o suporte não lê o catálogo: ficam os nomes padrão
  const c = useCarga(() => (ve("planos") ? get<Catalogo>("/plataforma/planos") : Promise.resolve<Catalogo | undefined>(undefined)), []);
  const nomes: Record<string, string> = { ...PLANO_PADRAO };
  c.dados?.itens.forEach((p) => { nomes[p.codigo] = p.nome; });
  return { nomes, ativos: (c.dados?.itens ?? []).filter((p) => p.ativo), testeDias: c.dados?.teste_dias };
}

const quantos = (n: number, um: string, varios: string) => `${num(n)} ${n === 1 ? um : varios}`;

type Janela =
  | { tipo: "plano"; plano: Plano | null }
  | { tipo: "duplicar" | "arquivar" | "excluir" | "realinhar"; plano: Plano }
  | { tipo: "servico"; servico: Servico | null }
  | { tipo: "dias" | "simular" };

/** SAAS-01B: planos, serviços e período de teste. Toda mudança vai para a auditoria. */
export function PlanosTela() {
  const { dono } = useAcesso();
  const c = useCarga(() => get<Catalogo>("/plataforma/planos"), []);
  const s = useCarga(() => get<Servicos>("/plataforma/servicos"), []);
  const [janela, setJanela] = useState<Janela | null>(null);
  const servicos = s.dados?.itens ?? [];
  const focar = useFocoDepois();
  const fechar = () => setJanela(null);
  const recarregar = () => {
    c.recarregar();
    s.recarregar();
  };
  const feito = (moveu?: boolean) => {
    // excluir e aplicar condições atuais removem o botão que abriu a janela; arquivar e reativar um serviço o mudam de lugar
    if (janela?.tipo === "excluir") focar("h-planos");
    if (janela?.tipo === "realinhar") focar(`pl-${janela.plano.codigo}`);
    if (janela?.tipo === "servico" && moveu) focar("pl-novo-servico");
    setJanela(null);
    recarregar();
  };
  return (
    <section className="scr" aria-labelledby="h-planos">
      <div className="page-head">
        <h1 id="h-planos" tabIndex={-1}>Planos</h1>
        {dono ? (
          <div className="actions">
            <button className="btn" disabled={!c.dados} onClick={() => setJanela({ tipo: "simular" })}>Simular alteração de preço</button>
            <button className="btn primary" disabled={!c.dados || !s.dados} onClick={() => setJanela({ tipo: "plano", plano: null })}>Novo plano</button>
          </div>
        ) : null}
      </div>
      <Estado c={c} linhas={4}>{(cat) => {
        const colunas = cat.itens.filter((p) => p.ativo);
        return (
          <>
            <ul className="pl-cartoes">
              {cat.itens.map((p) => <CartaoPlano key={p.codigo} p={p} servicos={servicos} abrir={setJanela} dono={dono} />)}
            </ul>
            <div className="grid">
              <Card classe="s12" titulo="Serviços" sub="Preço de referência do serviço contratado à parte." plano
                acao={dono ? <button id="pl-novo-servico" className="btn sm" disabled={!s.dados} onClick={() => setJanela({ tipo: "servico", servico: null })}>Novo serviço</button> : undefined}>
                <Estado c={s} linhas={5}>{(lista) => (lista.itens.length === 0 ? <Vazio titulo="Nenhum serviço" texto="Os serviços cadastrados aparecem aqui." /> : (
                    <div className="tw stack">
                      <table className="tbl-cards pl-matriz">
                        <thead>
                          <tr><th>Serviço</th><th className="r">Preço avulso por mês</th>{colunas.map((p) => <th key={p.codigo}>{p.nome}</th>)}{dono ? <th /> : null}</tr>
                        </thead>
                        <tbody>
                          {lista.itens.filter((x) => x.ativo).map((x) => (
                            <tr key={x.codigo}>
                              <td><b>{x.nome}</b><div className="muted">{x.descricao}</div></td>
                              <td data-l="Preço avulso por mês" className="r num">{preco(x.preco_mensal) ?? <span className="muted">Preço não definido</span>}</td>
                              {colunas.map((p) => (
                                <td key={p.codigo} data-l={p.nome}>
                                  {p.todos_servicos || p.modulos.includes(x.codigo) ? <Chip tom="ok">Incluído</Chip> : <span className="muted">Não incluído</span>}
                                </td>
                              ))}
                              {dono ? <td className="r"><button className="btn sm" aria-label={`Editar serviço ${x.nome}`} onClick={() => setJanela({ tipo: "servico", servico: x })}>Editar</button></td> : null}
                            </tr>
                          ))}
                        </tbody>
                      </table>
                      {lista.itens.some((x) => !x.ativo) ? (
                        <div className="pl-arquivados">
                          <h3>Serviços arquivados</h3>
                          {lista.itens.filter((x) => !x.ativo).map((x) => dono
                            ? <button key={x.codigo} className="btn sm" aria-label={`Editar serviço ${x.nome}`} onClick={() => setJanela({ tipo: "servico", servico: x })}>{x.nome}</button>
                            : <span key={x.codigo}>{x.nome}</span>)}
                        </div>
                      ) : null}
                    </div>
                  ))}</Estado>
              </Card>
              <Card classe="s8" titulo="Empresas por plano" plano>
                <div className="tw stack">
                  <table className="tbl-cards">
                    <thead><tr><th>Plano</th><th className="r">Empresas</th><th className="r">Com condições anteriores</th></tr></thead>
                    <tbody>
                      {cat.itens.map((p) => (
                        <tr key={p.codigo}>
                          <td><b>{p.nome}</b></td>
                          <td data-l="Empresas" className="r num">{num(p.empresas)}</td>
                          <td data-l="Com condições anteriores" className="r num">{num(p.contratos_antigos)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </Card>
              <Card classe="s4" titulo="Teste das empresas novas" acao={dono ? <button className="btn sm" onClick={() => setJanela({ tipo: "dias" })}>Alterar</button> : undefined}>
                <div className="days" data-testid="teste-dias">{cat.teste_dias}<small>dias</small></div>
                <p className="note">Aplica-se apenas a novos cadastros. Para uma empresa existente, use «Estender teste» na ficha dela.</p>
              </Card>
              {/* a quantidade de planos prontos muda com o catálogo: a chave relê o cartão */}
              {dono ? (
                <>
                  <CadastroPlanosCard key={cat.itens.filter((p) => p.ativo && p.visivel_cadastro && p.preco_mensal).length} />
                  <ServicosBloqueioCard />
                </>
              ) : null}
            </div>
            {janela?.tipo === "plano" ? <EditarPlano plano={janela.plano} planos={cat.itens} servicos={servicos} fechar={fechar} feito={feito} recarregar={recarregar} /> : null}
            {janela?.tipo === "duplicar" ? <DuplicarPlano plano={janela.plano} planos={cat.itens} fechar={fechar} feito={feito} /> : null}
            {janela?.tipo === "arquivar" ? <ArquivarPlano plano={janela.plano} recarregar={recarregar} fechar={fechar} feito={feito} /> : null}
            {janela?.tipo === "excluir" ? <ExcluirPlano plano={janela.plano} planos={cat.itens} recarregar={recarregar} fechar={fechar} feito={feito} /> : null}
            {janela?.tipo === "realinhar" ? <RealinharPlano codigo={janela.plano.codigo} nome={janela.plano.nome} fechar={fechar} feito={feito} /> : null}
            {janela?.tipo === "servico" ? <EditarServico servico={janela.servico} servicos={servicos} recarregar={recarregar} fechar={fechar} feito={feito} /> : null}
            {janela?.tipo === "simular" ? <SimularPreco planos={cat.itens.filter((p) => p.ativo)} fechar={fechar} /> : null}
            {janela?.tipo === "dias" ? <EditarDias atual={cat.teste_dias} versao={cat.teste_dias_versao} fechar={fechar} feito={feito} recarregar={recarregar} /> : null}
          </>
        );
      }}</Estado>
    </section>
  );
}

function CartaoPlano({ p, servicos, abrir, dono }: { p: Plano; servicos: Servico[]; abrir: (j: Janela) => void; dono: boolean }) {
  const ativos = servicos.filter((x) => x.ativo);
  const incluidos = p.todos_servicos ? ativos.length : ativos.filter((x) => p.modulos.includes(x.codigo)).length;
  const mensal = preco(p.preco_mensal);
  const anual = preco(p.preco_anual);
  const id = `pl-${p.codigo}`;
  return (
    <li className="card pl-cartao" aria-labelledby={id}>
      <div className="pl-topo">
        <h2 id={id} tabIndex={-1}>{p.nome}</h2>
        <Chip tom={p.ativo ? "ok" : ""} apagado={!p.ativo}>{p.ativo ? "Disponível" : "Arquivado"}</Chip>
      </div>
      <div className="pl-preco">
        {mensal ? <><strong className="num">{mensal}</strong> <small>por mês</small></> : <strong className="pl-sem">Preço não definido</strong>}
        {anual ? <div className="muted num">{anual} por ano</div> : null}
      </div>
      <p>{p.max_usuarios == null ? "Usuários sem limite" : quantos(p.max_usuarios, "usuário", "usuários")} · {p.max_lojas == null ? "lojas sem limite" : quantos(p.max_lojas, "loja", "lojas")}</p>
      <p>{quantos(p.empresas, "empresa", "empresas")} · {p.todos_servicos ? "todos os serviços" : `${incluidos} de ${quantos(ativos.length, "serviço", "serviços")}`}</p>
      {p.padrao ? <p className="note">Plano dos cadastros novos.</p> : null}
      {p.contratos_antigos > 0 ? (
        <div className="pl-antigos">
          <span>{p.contratos_antigos === 1 ? "1 empresa mantém condições anteriores." : `${num(p.contratos_antigos)} empresas mantêm condições anteriores.`}</span>
          {dono ? <button className="btn sm" aria-label={`Aplicar condições atuais: ${p.nome}`} onClick={() => abrir({ tipo: "realinhar", plano: p })}>Aplicar condições atuais</button> : null}
        </div>
      ) : null}
      {dono ? <div className="pl-botoes">
        <button className="btn sm" aria-label={`Editar ${p.nome}`} onClick={() => abrir({ tipo: "plano", plano: p })}>Editar</button>
        <button className="btn sm" aria-label={`Duplicar ${p.nome}`} onClick={() => abrir({ tipo: "duplicar", plano: p })}>Duplicar</button>
        {p.padrao ? null : (
          <>
            <button className="btn sm" aria-label={`${p.ativo ? "Arquivar" : "Reativar"} ${p.nome}`} onClick={() => abrir({ tipo: "arquivar", plano: p })}>{p.ativo ? "Arquivar" : "Reativar"}</button>
            <button className="btn sm danger" aria-label={`Excluir ${p.nome}`} onClick={() => abrir({ tipo: "excluir", plano: p })}>Excluir</button>
          </>
        )}
      </div> : null}
    </li>
  );
}
