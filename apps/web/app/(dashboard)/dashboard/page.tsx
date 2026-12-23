import { AccountOverview } from "@/components/dashboard/account-overview";

export default function DashboardPage() {
  return (
    <div className="space-y-6">
      <div className="space-y-1">
        <h1 className="text-3xl font-bold tracking-tight">Dashboard</h1>
        <p className="max-w-2xl text-sm text-muted-foreground leading-relaxed">
          MCP traffic, latency, and catalog health across your projects.
        </p>
      </div>
      <AccountOverview />
    </div>
  );
}
