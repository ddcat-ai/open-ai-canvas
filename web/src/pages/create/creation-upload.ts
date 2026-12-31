import { audioUploadTitleFromFileName } from "@/lib/audio-upload-title";
import { creationAttachmentFromAudio, creationAttachmentFromDocument, creationAttachmentFromImage, creationAttachmentFromVideo, creationAudioAsset, creationImageAsset, creationVideoAsset } from "./creation-assets";
import { uploadMediaFile } from "@/services/file-storage";
import { uploadImage } from "@/services/image-storage";

export async function uploadCreationAsset(file: File) {
    const metadata = { source: "create-upload", fileName: file.name };
    if (file.type.startsWith("image/")) {
        const uploaded = await uploadImage(file);
        return {
            asset: creationImageAsset({ title: file.name, uploaded, metadata }),
            attachment: creationAttachmentFromImage(file, uploaded),
        };
    }
    const uploaded = await uploadMediaFile(file, "create-upload");
    if (file.type.startsWith("video/")) {
        return {
            asset: creationVideoAsset({ title: file.name, uploaded, metadata }),
            attachment: creationAttachmentFromVideo(file, uploaded),
        };
    }
    if (file.type.startsWith("audio/")) {
        return {
            asset: creationAudioAsset({ title: audioUploadTitleFromFileName(file.name), uploaded, metadata }),
            attachment: creationAttachmentFromAudio(file, uploaded),
        };
    }
    return { attachment: creationAttachmentFromDocument(file, uploaded) };
}
