import { LockKeyhole } from 'lucide-react'
import type { ReactNode } from 'react'

/** The whole window of a lock screen: nothing of the shell around it. */
export function LockFrame({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="flex h-screen items-center justify-center bg-background p-6 text-[13px] text-foreground">
      <section aria-labelledby="lock-title" className="flex w-full max-w-sm flex-col gap-4 rounded-lg border bg-card p-6">
        <LockKeyhole aria-hidden className="size-6 text-primary" />
        <h1 id="lock-title" className="text-[19px] font-semibold tracking-[-0.01em]">
          {title}
        </h1>
        {children}
      </section>
    </div>
  )
}
