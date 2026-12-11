import type { Role } from "./types";

export type Perm = "read" | "post" | "reverse" | "master" | "audit" | "tally";

const grants: Record<string, Perm[]> = {
  FOUNDER_ADMIN: ["read", "post", "reverse", "master", "audit", "tally"],
  OPS_MANAGER: ["read", "post", "master"],
  INTERNAL_ACCOUNTANT: ["read", "post", "reverse", "master", "audit", "tally"],
  CA_AUDITOR_READONLY: ["read", "audit"],
};

export function can(role: Role, perm: Perm): boolean {
  return (grants[role] ?? ["read"]).includes(perm);
}

export function roleLabel(role: Role): string {
  switch (role) {
    case "FOUNDER_ADMIN":
      return "Founder";
    case "OPS_MANAGER":
      return "Operations";
    case "INTERNAL_ACCOUNTANT":
      return "Accountant";
    case "CA_AUDITOR_READONLY":
      return "Auditor";
    default:
      return role || "Member";
  }
}

export function defaultMode(role: Role): "founder" | "ca" {
  if (role === "INTERNAL_ACCOUNTANT" || role === "CA_AUDITOR_READONLY") return "ca";
  return "founder";
}
