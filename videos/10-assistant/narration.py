"""Spoken script, one entry per scene id in build.py. Paragraph breaks ("\n") become longer pauses."""

NARRATION = {
    "intro": (
        "Welcome back! Today, we're going to meet gorun's built-in assistant. "
        "It's a small language model, trained on gorun itself, that runs inside the web dashboard, on your own machine. "
        "It's set up as a Linux systems administrator: it answers from what it's shown, and asks when something's missing.\n"
        "It can explain why a run failed, summarise your runs, answer questions about your Gorunfile, write small tasks for you, and set up schedules.\n"
        "Before we start, the important part: it's experimental. It's an early version, it needs a lot more training, "
        "and it can still get things wrong. So read everything it writes.\n"
        "Same synthetic voice as before. The servers are stand-ins that only sleep, but every answer in this video is the model's own."
    ),
    "start": (
        "There's nothing to install. Start the dashboard with gorun web, as usual, and open the Assistant tab.\n"
        "The first question downloads what it needs: llama dot c p p, which runs the model, and the model itself, "
        "gorun's own fine-tune of Qwen three, four B, about two and a half gigabytes, under the Apache license. "
        "It's kept in gorun's cache folder, so that only happens once. It uses your graphics card when there's room, "
        "and Assistant settings, under the chat, shows where it's running, and how fast. Here, it's on the graphics card. When the card is busy, it says, in amber, that it's on the C P U, which is slower. "
        "And in a virtual machine, whose emulated graphics card is often slower still, an admin can turn on Run on the C P U only.\n"
        "And it's private. The model runs on this machine, so your Gorunfile and your run history never leave it. "
        "Your environment variables and template variables are never sent to the model at all."
    ),
    "diagnose": (
        "Let's break something. Here, nginx failed on web three, so its site and smoke test were skipped. "
        "On the Live page, or the run's History page, press Ask the assistant.\n"
        "It reads the failed task's command, its exit code and the end of its output, and tells you what went wrong: "
        "port eighty is already in use on web three. Then it suggests how to fix it."
    ),
    "summary": (
        "It can summarise, too. Ask it to sum up the recent runs, and you get each one, newest first, "
        "with how many tasks failed or were skipped, instead of clicking through every run. Then ask about the one that failed.\n"
        "And it knows your Gorunfile. Ask which tasks run on which servers, and it lists each server's tasks, in the order they run."
    ),
    "write": (
        "Now let's have it write some tasks. This is what we trained it hardest on.\n"
        "Ask for redis, installed and kept running, and it writes small tasks, one step each: install it, then enable and start it. "
        "Every task gets a check, so it's skipped when the step is already done, and a verify, so it fails if the step didn't work.\n"
        "For something bigger, like postgres with a nightly backup at one a.m., it splits the job into four tasks: install it, keep it running, create the database, and back it up. And it adds the schedule. "
        "gorun checks that every task loads, and sends a reply back to the model if a task is missing its check or verify.\n"
        "Press Save, and they're in your Gorunfile straight away, ready on the Tasks page.\n"
        "But read them first. The backup's check skips it whenever a dump file is there, "
        "so after the first night, it would never run again. "
        "And it wrote apt get, although we asked for db one, which runs Rocky. "
        "Those are exactly the kind of mistakes a small model still makes."
    ),
    "distro": (
        "It's told which distribution each server runs, from the server's distro setting, from what the latest runs read, or from Doctor. "
        "Ask for chrony on db one, and this time it gets it right: it gives us gorun's own tested task, with a part for each family. "
        "db one runs Rocky, so it gets the part that uses dnf. And a task that uses a package manager none of your servers has goes straight back to the model.\n"
        "Every task it writes is tested before you see it. Each command is parsed, and one that doesn't parse goes back to be fixed. "
        "To go further, pick a server in Try their checks on. gorun runs only the new tasks' checks there, which change nothing, "
        "and a check the server can't run goes back to the model too. If it's still broken, you get it in amber, to fix by hand."
    ),
    "schedules": (
        "It sets up schedules too, and it can change the ones you have. Ask it to move nightly disk to half past four, Sydney time, "
        "and it rewrites that schedule under the same name, with only the time changed.\n"
        "gorun checks every schedule the way it checks the Gorunfile: the target has to exist, and the timing and time zone have to be real. "
        "Save, and it's on the Schedules page, where you can still pause it, skip a run, or edit it.\n"
        "And the postgres backup's schedule is right too: zero one, star star star, one a.m. every night. "
        "The model works out each cron field from what you asked, minute, hour, day, month and weekday, before it writes the pattern."
    ),
    "sysadmin": (
        "It knows what it's for. Ask it for a banana bread recipe, and it politely declines: "
        "it's here for gorun, your tasks and runs, and Linux servers.\n"
        "And when a request is too vague to act on, like set up my servers, it doesn't guess. "
        "It asks which servers, which distribution, and what they should do, before it writes a single task."
    ),
    "generate": (
        "The Tasks page has the same thing as a form. Open Generate tasks, describe what you need, "
        "like backing up a folder every night, and press Generate. "
        "The tasks it writes are checked, and listed right there, not saved yet, for you to review before you save. "
        "Here, it wrote the backup task, but not the nightly schedule, so we'd add that ourselves."
    ),
    "experimental": (
        "So, how good is it? This is version ten of the model. On a hundred and twenty test questions, it gets a hundred and three right, up from ninety nine for version eight. "
        "It wrote every one of the twenty tasks we asked for in the chat, but it still slips on quoting, and gorun sends those back for it to fix. "
        "But it's still weak on general questions about gorun. gorun hands it the matching sections of its docs, "
        "and it still makes up options and settings that don't exist. "
        "Check those against the docs, on go dash run dot dev.\n"
        "It needs much more training, and it'll get better with every version. "
        "It never runs anything or changes your servers by itself."
    ),
    "models": (
        "You can also have someone else answer. Under Assistant settings, in the Provider panel, an admin picks the built-in model, Claude with an Anthropic A P I key, "
        "or OpenAI or any OpenAI compatible A P I, such as Ollama. It switches at once, and lasts across restarts. "
        "With a hosted A P I, your Gorunfile and run output are sent there, and the page says the chat isn't private.\n"
        "Or use another local model. The Models panel lists every model on this machine. "
        "Open switches to one and loads it, Close frees its memory, and Delete removes one you don't need. "
        "Once you've added users, only an admin can do this. And since everyone shares the model, it won't switch while someone is still chatting, unless you say so.\n"
        "Search finds models on Hugging Face, any GGUF model llama.cpp can run, with their licences. "
        "Open one to see its sizes, smallest first, and Download one. It downloads in the background, "
        "and is checked against the digest Hugging Face publishes before you can open it. "
        "Just remember: gorun's prompts are tuned for its own model, so others usually answer worse.\n"
        "You can also point G O R U N L L M model at a model file, or a link to one.\n"
        "Or set G O R U N L L M U R L to a model server, like Ollama, L M Studio, or a hosted one. "
        "If that server isn't on your machine, the page warns you, in amber, that your Gorunfile and run output are sent there.\n"
        "And one model serves everyone. Questions wait in a queue, so more people never costs more memory, just a short wait."
    ),
    "training": (
        "And here's how you can help it get better. On the Assistant page, an admin can open Training data, and turn on capture. "
        "It's off until you do, and while it's on, the page tells everyone who uses it.\n"
        "Every answer is then kept in your history database, rated or not: the whole conversation, the context the model saw, the reply, "
        "whether its tasks loaded, whether you saved them, and how they ran afterwards. Each answer gets a thumbs up and a thumbs down, so you can say whether it was right.\n"
        "Export J S O N L downloads it all, a line for each conversation, ready for training, with addresses and keys replaced. Nothing is sent anywhere unless you send it."
    ),
    "outro": (
        "So that's the assistant. It explains failures, summarises runs, writes small tasks with a check and a verify, and sets up schedules, "
        "all on your own machine.\n"
        "Remember, it's experimental, so review every task before you run it.\n"
        "Thanks so much for watching, and I'll see you next time!"
    ),
}
