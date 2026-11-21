# Design Brief – Desktop assistant

Brief to give to Claude Design to design the interface of the desktop assistant (Wails application, React in strict TypeScript).

## Context

A desktop application acting as an executive assistant: chat with an AI agent that handles tasks, notes, files, emails and web search, extensible through plugins. It connects to remote models (Claude, OpenRouter) or local ones (LM Studio). Target user: a demanding professional, daily and prolonged use.

## Design principles

- **Sober and dense**: a work tool, not a showcase. Readable for hours.
- **Visible trust**: the user always knows what the agent is going to do, with which model, and whether an action is awaiting their validation.
- **Human control**: every sensitive action goes through a clear validation, never ambiguous.
- **Consistency**: modules and plugins share one visual language.
- Light and dark themes, accessibility (contrasts, full keyboard navigation).

## Visual stack

- **Tailwind CSS** for styling.
- **shadcn/ui** for the components: based on Radix (accessibility, keyboard navigation), copied into the repository's `shared/ui`, hence fully customisable.
- **Design tokens** as CSS variables (colours, radii, spacing), consumed by Tailwind: the light and dark themes change only the variables.
- **Icons**: Lucide, consistent with shadcn/ui.
- The mock-ups must remain achievable with these components: prefer the existing shadcn/ui components (Dialog, Sheet, Command, Tabs, Toast…) over custom components.

## Visual direction

A neutral and sober base in the spirit of Linear or Raycast, with a touch of warmth so that the assistant does not feel cold.

- **Colours**: slightly warm greys (Tailwind's stone family); a single accent colour, amber or soft orange, reserved for the main actions.
- **Semantic colours, never decorative**: amber for pending validation and the taint banner; red for destructive actions; green for successes.
- **Typography**: Inter for the interface; JetBrains Mono for code and tool calls.
- **Density**: compact spacing, slightly rounded corners, few shadows, thin borders; content takes precedence over decoration.
- **Polished dark theme as a priority**, on a par with the light one, WCAG AA compliant contrasts.

## General structure

- **Left sidebar**: list of conversations (search, pinning), access to the modules (Tasks, Notes, Emails, Files), installed plugins, settings.
- **Central area**: current conversation.
- **Collapsible right panel**: dedicated view of the active module (e.g. the to-do list open next to the chat).
- **Conversation header**: title, model selector with a local / remote indicator, token consumption of the conversation.
- Icon in the system tray with quick access and an indicator of pending validations.

## Screens and components

### 1. Chat

- User and assistant messages, text displayed as it arrives.
- Tool calls displayed as compact, expandable blocks: tool name, status (running, succeeded, refused, error), duration.
- Module results rendered with their dedicated view directly in the thread.
- Cancel button visible while the agent is working.

### 2. Taint banner

Displayed at the top of a conversation as soon as it contains external content: "This conversation contains external content: every action will require human validation." Visible but not alarming, persistent.

### 3. Validation window

The central component of the product.

- What is going to be done, in plain language, with the tool concerned.
- Readable call chain (e.g. "The Docker plugin wants to send this email").
- Reason for the request: configuration or tainted conversation.
- Editable dedicated view when there is one (email draft, list of files to delete).
- Actions: Approve, Refuse with an optional note for the model, scope "once" or "for this session" (only "once" if tainted).
- "local, unreviewed" or "unknown author" badge for the plugins concerned.

### 4. Module views

- **Tasks**: list with checkboxes, due dates, priority, quick add.
- **Notes**: list and Markdown editor.
- **Emails**: inbox, reading an email, editable draft (recipients, subject, body) with a Send button.
- **Files**: search results, preview, deletion confirmation listing the files.
- **Web search**: results with sources.

### 5. Notification centre

List of notifications (pending validation, scheduled task completed, failed plugin, budget alert), click through to the relevant conversation or view.

### 6. Settings

- Providers and models, API keys (masked input, stored in the system keychain).
- Permissions per tool or per pattern: automatic, to confirm, forbidden. A clear screen, without ambiguity.
- Allowed folders, notifications, budget.
- Settings screens of the modules and plugins generated from their manifest: plan for a generic form system.
- Confirmation screen for external changes to the configuration (differences displayed).

### 7. Plugin catalogue

Search, detailed page (description, author, version, requested permissions), installation with a permission acceptance screen, updates, management of trusted authors.

### 8. Plugin editor

Code editor, manifest form, test console (tool calls, calls to the host, permissions), compilation status, Submit button.

### 9. Cost tracking

Consumption and costs per conversation, day, month and provider.

## Expected deliverables

- Mock-ups of screens 1 to 9, light and dark themes.
- Component library: messages, tool blocks, validation window, trust badges, banner, forms.
- Priority: chat, validation window and the Tasks and Emails module views.
