import { File, FileAudio, FileImage, FileText, FileType2, FileVideo, type LucideIcon } from 'lucide-react'
import type { AttachmentKind } from '../model/thread'

/** The icon of each kind of attachment, in the composer's chips and the thread's cards. */
export const KIND_ICONS: Record<AttachmentKind, LucideIcon> = {
  image: FileImage,
  text: FileText,
  pdf: FileType2,
  office: File,
  audio: FileAudio,
  video: FileVideo,
}
