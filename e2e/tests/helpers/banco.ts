import { execFileSync } from "node:child_process";

// Ajuste direto no banco da pilha do E2E, para preparar o que a API não deixa fazer (saldo adulterado, data no passado).
// Só roda com E2E_DB (nome do banco da pilha); E2E_PG_CONTAINER troca o contêiner (padrão nitrous-dev-postgres-1).
// Sem E2E_DB devolve false e o spec segue pelo caminho sem banco (respostas trocadas por page.route).
export function sqlNoBanco(sql: string): boolean {
  const banco = process.env.E2E_DB;
  if (!banco) return false;
  execFileSync("docker", ["exec", process.env.E2E_PG_CONTAINER ?? "nitrous-dev-postgres-1", "psql", "-U", "nitrous", "-d", banco, "-v", "ON_ERROR_STOP=1", "-c", sql]);
  return true;
}
