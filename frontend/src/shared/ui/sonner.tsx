import { Toaster as Sonner, type ToasterProps } from 'sonner'

/** Internal toasts (shadcn/ui Sonner), on the theme tokens. */
export function Toaster(props: ToasterProps) {
  return (
    <Sonner
      position="bottom-right"
      toastOptions={{
        classNames: {
          toast: 'bg-card text-card-foreground border border-border shadow-lg rounded-lg font-sans text-[13px]',
          description: 'text-muted-foreground',
        },
      }}
      {...props}
    />
  )
}
