type GitHubSkillSourceProps = {
    skill: { sourceUrl: string; sourceRef: string; sourceSubdir: string };
};

export function GitHubSkillSource({ skill }: GitHubSkillSourceProps) {
    const { sourceUrl, sourceRef, sourceSubdir } = skill;
    const path = [sourceRef, ...(sourceSubdir ? sourceSubdir.split("/") : [])].map(encodeURIComponent).join("/");
    const url = sourceRef ? `${sourceUrl}/tree/${path}` : sourceUrl;
    const label = sourceSubdir || sourceUrl.replace("https://github.com/", "");
    return (
        <a href={url} title={url} target="_blank" rel="noreferrer" className="break-all underline underline-offset-2">
            {label}
        </a>
    );
}
