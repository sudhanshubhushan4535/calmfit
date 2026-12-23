#!/usr/bin/env python3
"""Builds seed/exercises.json: the 16 original exercises (unchanged ids, text and images) plus the
hand-curated library below (D55). Run from the repo root: python3 seed/build_catalog.py

Engine config (R1, R2) is derived, never hand-typed per row:
- equipment barbell/dumbbell/machine/cable -> the engine runs (CalmFit auto); anything else
  (bodyweight, kettlebell, EZ bar, bands) has no engine config and uses R18 or history only;
- muscle_size: small for shoulders, arms, traps and core, big otherwise (calves stay big, as seeded);
- rep_scheme: high_rep for calves and core, standard otherwise;
- weight step: 2.5 kg barbell/dumbbell/EZ bar, 5 kg machine/cable, 4 kg kettlebell, none for bodyweight.
"""
import json
import pathlib

ROOT = pathlib.Path(__file__).resolve().parent
OUT = ROOT / "exercises.json"
ENGINE_EQUIPMENT = {"barbell", "dumbbell", "machine", "cable"}
STEP = {"barbell": 2500, "dumbbell": 2500, "machine": 5000, "cable": 5000, "ez_bar": 2500, "kettlebell": 4000}
SMALL_GROUPS = {"shoulders", "biceps", "triceps", "forearms", "core"}
HIGH_REP_GROUPS = {"calves", "core"}
# Rest between sets for a newly added exercise (D78, user decision): 3:00 for the big compound
# lifts below, 1:30 for everything else (cable and machine rows, pulldowns, isolation, core, calves,
# holds and carries). A routine stores its own rest per slot, so saved routines keep theirs.
LONG_REST_S = 180
DEFAULT_REST_S = 90
LONG_REST = {
    # squats
    "Barbell_Squat", "Front_Squat", "Hack_Squat", "Smith_Machine_Squat",
    # deadlifts, incl. Romanian
    "Barbell_Deadlift", "Sumo_Deadlift", "Trap_Bar_Deadlift", "Kettlebell_Deadlift",
    "Romanian_Deadlift", "Dumbbell_Romanian_Deadlift", "Single-Leg_Romanian_Deadlift",
    # hip thrusts, leg press
    "Barbell_Hip_Thrust", "Leg_Press",
    # bench, incline and shoulder presses
    "Barbell_Bench_Press", "Incline_Barbell_Bench_Press", "Decline_Barbell_Bench_Press", "Close-Grip_Bench_Press",
    "Smith_Machine_Bench_Press", "Machine_Chest_Press", "Dumbbell_Bench_Press", "Incline_Dumbbell_Press",
    "Neutral-Grip_Dumbbell_Press", "Barbell_Overhead_Press", "Dumbbell_Shoulder_Press", "Arnold_Press",
    "Machine_Shoulder_Press", "Landmine_Press",
    # barbell rows, pull-ups, dips
    "Bent_Over_Barbell_Row", "Pull-Up", "Chin-Up", "Chest_Dip", "Triceps_Dip",
}

# The original 16 keep everything they had; only the new library fields are added.
ORIGINAL = {
    "Incline_Dumbbell_Press": ("chest", ["front_delt", "triceps"], 120),
    "Butterfly": ("chest", [], 60),
    "Dumbbell_Shoulder_Press": ("shoulders", ["triceps"], 90),
    "Side_Lateral_Raise": ("shoulders", [], 60),
    "Triceps_Pushdown": ("triceps", [], 60),
    "Close-Grip_Front_Lat_Pulldown": ("back", ["biceps"], 90),
    "Seated_Cable_Rows": ("back", ["lats", "biceps"], 90),
    "Upright_Barbell_Row": ("shoulders", ["side_delt"], 90),
    "Reverse_Machine_Flyes": ("shoulders", ["mid_back"], 60),
    "Hammer_Curls": ("biceps", ["forearms"], 60),
    "Two-Arm_Dumbbell_Preacher_Curl": ("biceps", [], 60),
    "Barbell_Squat": ("quads", ["glutes", "lower_back"], 150),
    "Barbell_Hip_Thrust": ("glutes", ["hamstrings"], 120),
    "Seated_Leg_Curl": ("hamstrings", [], 60),
    "Leg_Extensions": ("quads", [], 60),
    "Seated_Calf_Raise": ("calves", [], 60),
}

# (id, name, equipment, group, target, movement, secondary, steps, cues)
LIB = [
    # Chest
    ("Barbell_Bench_Press", "Barbell Bench Press", "barbell", "chest", "mid_chest", "compound", ["triceps", "front_delt"],
     ["Lie on the bench with eyes under the bar and feet flat on the floor.", "Unrack with a grip a little wider than shoulders and lower the bar to mid-chest.", "Press back up until the arms are straight over the shoulders."],
     ["Shoulder blades pinched and down", "Touch the chest lightly; no bounce"]),
    ("Incline_Barbell_Bench_Press", "Incline Barbell Bench Press", "barbell", "chest", "upper_chest", "compound", ["front_delt", "triceps"],
     ["Set the bench to about 30 degrees and lie back under the bar.", "Lower the bar to the upper chest just below the collarbone.", "Press up and slightly back over the shoulders."],
     ["Keep the shoulder blades tucked", "Elbows about 45 degrees from the body"]),
    ("Decline_Barbell_Bench_Press", "Decline Barbell Bench Press", "barbell", "chest", "mid_chest", "compound", ["triceps"],
     ["Hook your legs into the decline bench and lie back.", "Lower the bar under control to the lower chest.", "Press back up to straight arms."],
     ["Ask for a spotter to unrack", "Control the bar on the way down"]),
    ("Dumbbell_Bench_Press", "Dumbbell Bench Press", "dumbbell", "chest", "mid_chest", "compound", ["triceps", "front_delt"],
     ["Sit with the dumbbells on your thighs, then lie back and bring them to chest level.", "Press up until the arms are straight and the dumbbells nearly touch.", "Lower slowly until you feel a stretch in the chest."],
     ["Wrists stacked over the elbows", "Lower for two seconds"]),
    ("Dumbbell_Flyes", "Dumbbell Flyes", "dumbbell", "chest", "mid_chest", "isolation", ["front_delt"],
     ["Lie on a flat bench holding dumbbells above the chest, palms facing.", "With a slight bend in the elbows, open the arms wide in an arc.", "Squeeze the chest to bring the dumbbells back together."],
     ["Keep the elbow bend fixed", "Stop when you feel a stretch, not pain"]),
    ("Incline_Dumbbell_Flyes", "Incline Dumbbell Flyes", "dumbbell", "chest", "upper_chest", "isolation", ["front_delt"],
     ["Set the bench to about 30 degrees and hold dumbbells above the chest.", "Open the arms wide in an arc with soft elbows.", "Bring them back together over the upper chest."],
     ["Slow on the way down", "Think hugging a big tree"]),
    ("Cable_Crossover", "Cable Crossover", "cable", "chest", "mid_chest", "isolation", ["front_delt"],
     ["Set both pulleys high and take a handle in each hand with a split stance.", "Bring the handles down and together in front of your hips.", "Return slowly until the chest is stretched."],
     ["Lean slightly forward, chest proud", "Squeeze for a second at the bottom"]),
    ("Low_Cable_Crossover", "Low-to-High Cable Fly", "cable", "chest", "upper_chest", "isolation", ["front_delt"],
     ["Set both pulleys low and take a handle in each hand.", "Sweep the handles up and together to chin height.", "Lower back under control."],
     ["Palms face up and in", "Lift with the chest, not the shoulders"]),
    ("Machine_Chest_Press", "Machine Chest Press", "machine", "chest", "mid_chest", "compound", ["triceps", "front_delt"],
     ["Adjust the seat so the handles line up with mid-chest.", "Press the handles forward until the arms are straight.", "Return slowly until the chest is stretched."],
     ["Back flat against the pad", "Don't lock the elbows hard"]),
    ("Smith_Machine_Bench_Press", "Smith Machine Bench Press", "machine", "chest", "mid_chest", "compound", ["triceps"],
     ["Place a flat bench so the bar lines up with mid-chest.", "Unhook the bar and lower it to the chest.", "Press back up and re-hook at the top."],
     ["Feet planted, shoulder blades back", "Even pressure through both hands"]),
    ("Push-Up", "Push-Up", "bodyweight", "chest", "mid_chest", "compound", ["triceps", "front_delt", "abs"],
     ["Start in a plank with hands a little wider than shoulders.", "Lower your chest towards the floor in one straight line.", "Push the floor away back to the start."],
     ["Body straight from head to heels", "Elbows angle back, not straight out"]),
    ("Incline_Push-Up", "Incline Push-Up", "bodyweight", "chest", "mid_chest", "compound", ["triceps"],
     ["Place your hands on a bench or box, body straight.", "Lower the chest to the edge.", "Push back up to straight arms."],
     ["Higher hands make it easier", "Keep the hips in line"]),
    ("Chest_Dip", "Chest Dip", "bodyweight", "chest", "mid_chest", "compound", ["triceps", "front_delt"],
     ["Support yourself on parallel bars with straight arms.", "Lean the torso forward and lower until the shoulders are just below the elbows.", "Press back up to straight arms."],
     ["Lean forward to hit the chest", "Stop if the shoulders pinch"]),
    ("Pec_Deck_Fly", "Pec Deck Fly", "machine", "chest", "mid_chest", "isolation", [],
     ["Sit with the handles at chest height and arms open.", "Bring the handles together in front of the chest.", "Open back slowly until you feel a stretch."],
     ["Keep the chest up against the pad", "Don't let the weight stack slam"]),
    # Back
    ("Wide-Grip_Lat_Pulldown", "Wide-Grip Lat Pulldown", "cable", "back", "lats", "compound", ["biceps", "rear_delt"],
     ["Sit with thighs under the pads and grip the bar wider than shoulders.", "Pull the bar down to the upper chest.", "Let it rise slowly until the arms are straight."],
     ["Lead with the elbows", "Chest up; slight lean back only"]),
    ("Pull-Up", "Pull-Up", "bodyweight", "back", "lats", "compound", ["biceps", "mid_back"],
     ["Hang from a bar with an overhand grip a little wider than shoulders.", "Pull until your chin is over the bar.", "Lower all the way to straight arms."],
     ["Start each rep from a dead hang", "Squeeze the shoulder blades down"]),
    ("Chin-Up", "Chin-Up", "bodyweight", "back", "lats", "compound", ["biceps"],
     ["Hang from a bar with palms facing you, shoulder-width apart.", "Pull until your chin clears the bar.", "Lower slowly to straight arms."],
     ["Drive the elbows to the ribs", "No kipping"]),
    ("Bent_Over_Barbell_Row", "Bent-Over Barbell Row", "barbell", "back", "mid_back", "compound", ["lats", "biceps", "lower_back"],
     ["Hinge at the hips with a flat back, bar hanging at the knees.", "Row the bar to your lower ribs.", "Lower under control to straight arms."],
     ["Flat back, hips back", "Pull with the elbows, not the hands"]),
    ("One-Arm_Dumbbell_Row", "One-Arm Dumbbell Row", "dumbbell", "back", "lats", "compound", ["mid_back", "biceps"],
     ["Put one knee and hand on a bench, other foot on the floor.", "Row the dumbbell up towards your hip.", "Lower until the arm is straight."],
     ["Keep the torso square to the floor", "Pull the elbow back to the hip"]),
    ("Chest-Supported_Dumbbell_Row", "Chest-Supported Dumbbell Row", "dumbbell", "back", "mid_back", "compound", ["rear_delt", "biceps"],
     ["Lie face down on an incline bench with a dumbbell in each hand.", "Row both dumbbells up, squeezing the shoulder blades.", "Lower to straight arms."],
     ["Chest stays on the pad", "Pause at the top"]),
    ("T-Bar_Row", "T-Bar Row", "machine", "back", "mid_back", "compound", ["lats", "biceps"],
     ["Stand on the platform and take the handles with a flat back.", "Row the handles to your chest.", "Lower until the arms are straight."],
     ["Hips back, back flat", "Don't jerk the weight up"]),
    ("Seated_Machine_Row", "Seated Machine Row", "machine", "back", "mid_back", "compound", ["lats", "biceps"],
     ["Sit with the chest against the pad and grip the handles.", "Pull the handles back until the elbows pass the torso.", "Return slowly to straight arms."],
     ["Squeeze the shoulder blades together", "Keep the chest on the pad"]),
    ("Straight-Arm_Pulldown", "Straight-Arm Pulldown", "cable", "back", "lats", "isolation", [],
     ["Stand facing a high pulley holding a bar with straight arms.", "Sweep the bar down to your thighs.", "Let it rise slowly back to eye level."],
     ["Arms stay nearly straight", "Hinge slightly at the hips"]),
    ("Barbell_Deadlift", "Barbell Deadlift", "barbell", "back", "lower_back", "compound", ["glutes", "hamstrings", "upper_traps"],
     ["Stand with mid-foot under the bar and grip just outside the legs.", "Brace, then push the floor away and stand up tall.", "Lower by pushing the hips back, bar close to the legs."],
     ["Bar stays against the legs", "Brace before every rep"]),
    ("Barbell_Shrug", "Barbell Shrug", "barbell", "back", "upper_traps", "isolation", [],
     ["Stand holding a barbell at arm's length.", "Lift the shoulders straight up towards the ears.", "Lower slowly."],
     ["Straight up and down; no rolling", "Pause at the top"]),
    ("Dumbbell_Shrug", "Dumbbell Shrug", "dumbbell", "back", "upper_traps", "isolation", [],
     ["Stand holding dumbbells at your sides.", "Shrug the shoulders up towards the ears.", "Lower under control."],
     ["Arms stay straight", "Hold the top for a second"]),
    ("Back_Extension", "Back Extension", "bodyweight", "back", "lower_back", "isolation", ["glutes", "hamstrings"],
     ["Set the pad just below your hips and cross the arms on the chest.", "Lower the torso by bending at the hips.", "Raise until the body is in a straight line."],
     ["Don't arch past straight", "Move slowly"]),
    ("Inverted_Row", "Inverted Row", "bodyweight", "back", "mid_back", "compound", ["biceps", "rear_delt"],
     ["Hang under a bar set at waist height, body straight.", "Pull your chest to the bar.", "Lower to straight arms."],
     ["Body stays rigid like a plank", "Lower bar height makes it harder"]),
    ("Single-Arm_Cable_Row", "Single-Arm Cable Row", "cable", "back", "lats", "compound", ["mid_back", "biceps"],
     ["Set a pulley at chest height and take the handle in one hand.", "Row the handle to your side.", "Return slowly until the arm is straight."],
     ["Don't twist the torso", "Elbow close to the body"]),
    # Shoulders
    ("Barbell_Overhead_Press", "Barbell Overhead Press", "barbell", "shoulders", "front_delt", "compound", ["triceps", "upper_chest"],
     ["Stand with the bar on the front of the shoulders, grip just outside them.", "Press the bar straight overhead, moving the head back slightly.", "Lower back to the shoulders."],
     ["Squeeze the glutes, ribs down", "Bar path straight up"]),
    ("Arnold_Press", "Arnold Press", "dumbbell", "shoulders", "front_delt", "compound", ["side_delt", "triceps"],
     ["Sit holding dumbbells at chin height, palms facing you.", "Press up while rotating the palms to face forward.", "Reverse the rotation as you lower."],
     ["Smooth rotation, no rush", "Don't arch the lower back"]),
    ("Machine_Shoulder_Press", "Machine Shoulder Press", "machine", "shoulders", "front_delt", "compound", ["triceps"],
     ["Adjust the seat so the handles start at shoulder height.", "Press the handles overhead.", "Lower slowly to the start."],
     ["Back flat on the pad", "Stop just short of lockout"]),
    ("Cable_Lateral_Raise", "Cable Lateral Raise", "cable", "shoulders", "side_delt", "isolation", [],
     ["Stand side-on to a low pulley holding the handle in the far hand.", "Raise the arm out to the side to shoulder height.", "Lower slowly."],
     ["Lead with the elbow", "Keep tension at the bottom"]),
    ("Machine_Lateral_Raise", "Machine Lateral Raise", "machine", "shoulders", "side_delt", "isolation", [],
     ["Sit with the pads on the outside of your upper arms.", "Raise the arms out to shoulder height.", "Lower under control."],
     ["Shoulders down, away from the ears", "Pause at the top"]),
    ("Front_Dumbbell_Raise", "Front Dumbbell Raise", "dumbbell", "shoulders", "front_delt", "isolation", [],
     ["Stand holding dumbbells in front of the thighs.", "Raise them forward to shoulder height with soft elbows.", "Lower slowly."],
     ["No swinging", "Stop at shoulder height"]),
    ("Bent_Over_Reverse_Fly", "Bent-Over Dumbbell Reverse Fly", "dumbbell", "shoulders", "rear_delt", "isolation", ["mid_back"],
     ["Hinge forward with a flat back, dumbbells hanging below the chest.", "Raise the arms out to the sides.", "Lower slowly."],
     ["Lead with the pinkies", "Light weight, strict form"]),
    ("Cable_Rear_Delt_Fly", "Cable Rear Delt Fly", "cable", "shoulders", "rear_delt", "isolation", ["mid_back"],
     ["Set both pulleys at shoulder height and cross the cables, one in each hand.", "Pull the arms out and back until they line up with the shoulders.", "Return under control."],
     ["Arms nearly straight", "Squeeze the back of the shoulders"]),
    ("Face_Pull", "Face Pull", "cable", "shoulders", "rear_delt", "isolation", ["mid_back", "upper_traps"],
     ["Set a rope at face height and grip it with palms facing in.", "Pull the rope towards your face, splitting the ends.", "Return slowly."],
     ["Elbows high", "Pull the ends apart past your ears"]),
    ("Pike_Push-Up", "Pike Push-Up", "bodyweight", "shoulders", "front_delt", "compound", ["triceps"],
     ["Start in a push-up position and walk the feet in, hips high.", "Bend the elbows to lower the head towards the floor.", "Press back up."],
     ["Hips stay high", "Head goes in front of the hands"]),
    ("Dumbbell_Upright_Row", "Dumbbell Upright Row", "dumbbell", "shoulders", "side_delt", "compound", ["upper_traps"],
     ["Stand holding dumbbells in front of the thighs.", "Pull them up along the body to mid-chest.", "Lower under control."],
     ["Elbows lead and stay above the hands", "Stop at mid-chest"]),
    # Biceps
    ("Barbell_Curl", "Barbell Curl", "barbell", "biceps", "biceps", "isolation", ["forearms"],
     ["Stand holding a barbell with an underhand, shoulder-width grip.", "Curl the bar up to the shoulders.", "Lower slowly to straight arms."],
     ["Elbows stay pinned at the sides", "No body swing"]),
    ("EZ-Bar_Curl", "EZ-Bar Curl", "ez_bar", "biceps", "biceps", "isolation", ["forearms"],
     ["Hold the EZ bar on the angled grips, arms straight.", "Curl it up towards the shoulders.", "Lower under control."],
     ["Squeeze at the top", "Full stretch at the bottom"]),
    ("Dumbbell_Bicep_Curl", "Dumbbell Bicep Curl", "dumbbell", "biceps", "biceps", "isolation", ["forearms"],
     ["Stand with dumbbells at your sides, palms forward.", "Curl both dumbbells up to the shoulders.", "Lower slowly."],
     ["Keep the elbows still", "Turn the pinky up at the top"]),
    ("Incline_Dumbbell_Curl", "Incline Dumbbell Curl", "dumbbell", "biceps", "biceps", "isolation", [],
     ["Sit back on an incline bench with arms hanging straight down.", "Curl the dumbbells up without moving the upper arms.", "Lower all the way down."],
     ["Let the arms hang behind the body", "Slow negative"]),
    ("Concentration_Curl", "Concentration Curl", "dumbbell", "biceps", "biceps", "isolation", [],
     ["Sit and rest the back of your upper arm on the inside of your thigh.", "Curl the dumbbell up towards the shoulder.", "Lower slowly."],
     ["Upper arm stays on the thigh", "Squeeze hard at the top"]),
    ("Cable_Curl", "Cable Curl", "cable", "biceps", "biceps", "isolation", [],
     ["Stand facing a low pulley holding a straight bar.", "Curl the bar up to the shoulders.", "Lower under control."],
     ["Elbows by your sides", "Constant tension; no rest at the bottom"]),
    ("Machine_Preacher_Curl", "Machine Preacher Curl", "machine", "biceps", "biceps", "isolation", [],
     ["Sit with the upper arms flat on the pad.", "Curl the handles up.", "Lower slowly to nearly straight arms."],
     ["Don't lift the elbows off the pad", "Control the bottom"]),
    ("Rope_Hammer_Curl", "Rope Hammer Curl", "cable", "biceps", "brachialis", "isolation", ["forearms"],
     ["Attach a rope to a low pulley and hold the ends, palms facing in.", "Curl the rope up to the shoulders.", "Lower under control."],
     ["Thumbs up the whole time", "Elbows still"]),
    # Triceps
    ("Rope_Triceps_Pushdown", "Rope Triceps Pushdown", "cable", "triceps", "triceps", "isolation", [],
     ["Attach a rope to a high pulley and hold the ends.", "Push down and split the rope at the bottom.", "Let it rise until the forearms pass parallel."],
     ["Elbows pinned to the sides", "Spread the rope at the bottom"]),
    ("Overhead_Cable_Triceps_Extension", "Overhead Cable Triceps Extension", "cable", "triceps", "triceps", "isolation", [],
     ["Face away from a high pulley holding a rope behind your head.", "Extend the arms forward and up until straight.", "Return slowly to a deep stretch."],
     ["Elbows point forward", "Big stretch at the back"]),
    ("Dumbbell_Overhead_Triceps_Extension", "Dumbbell Overhead Triceps Extension", "dumbbell", "triceps", "triceps", "isolation", [],
     ["Sit holding one dumbbell overhead with both hands.", "Lower it behind your head by bending the elbows.", "Extend back to straight arms."],
     ["Elbows stay close to the head", "Ribs down"]),
    ("EZ-Bar_Skullcrusher", "EZ-Bar Skullcrusher", "ez_bar", "triceps", "triceps", "isolation", [],
     ["Lie on a bench holding the EZ bar over your chest.", "Bend the elbows to lower the bar towards your forehead.", "Extend back to straight arms."],
     ["Upper arms stay still", "Lower slowly"]),
    ("Close-Grip_Bench_Press", "Close-Grip Bench Press", "barbell", "triceps", "triceps", "compound", ["mid_chest", "front_delt"],
     ["Lie on a bench and grip the bar about shoulder-width.", "Lower the bar to the lower chest, elbows close.", "Press back up."],
     ["Elbows tucked to the body", "Hands no closer than shoulder-width"]),
    ("Triceps_Dip", "Triceps Dip", "bodyweight", "triceps", "triceps", "compound", ["mid_chest", "front_delt"],
     ["Support yourself on parallel bars with an upright torso.", "Bend the elbows to lower until they reach 90 degrees.", "Press back to straight arms."],
     ["Torso upright for triceps", "Elbows point back"]),
    ("Bench_Dip", "Bench Dip", "bodyweight", "triceps", "triceps", "compound", [],
     ["Place your hands on a bench behind you, legs out in front.", "Lower your body by bending the elbows.", "Push back up."],
     ["Hips close to the bench", "Bent knees make it easier"]),
    ("Dumbbell_Triceps_Kickback", "Dumbbell Triceps Kickback", "dumbbell", "triceps", "triceps", "isolation", [],
     ["Hinge forward with the upper arm along your side.", "Straighten the arm behind you.", "Return slowly to 90 degrees."],
     ["Upper arm stays still", "Squeeze at full extension"]),
    ("Machine_Triceps_Extension", "Machine Triceps Extension", "machine", "triceps", "triceps", "isolation", [],
     ["Sit with your elbows on the pad and grip the handles.", "Extend the arms fully.", "Return under control."],
     ["Elbows stay on the pad", "Full lockout each rep"]),
    # Forearms
    ("Dumbbell_Wrist_Curl", "Dumbbell Wrist Curl", "dumbbell", "forearms", "forearms", "isolation", [],
     ["Sit with forearms on your thighs, palms up, wrists past the knees.", "Curl the dumbbells up using only the wrists.", "Lower slowly."],
     ["Only the wrists move", "Light weight, high reps"]),
    ("Reverse_Grip_EZ-Bar_Curl", "Reverse-Grip EZ-Bar Curl", "ez_bar", "forearms", "forearms", "isolation", ["brachialis"],
     ["Hold the EZ bar with palms facing down.", "Curl it up towards the shoulders.", "Lower under control."],
     ["Wrists stay straight", "Elbows by the sides"]),
    # Quads
    ("Front_Squat", "Front Squat", "barbell", "quads", "quads", "compound", ["glutes", "abs"],
     ["Rest the bar on the front of the shoulders with elbows high.", "Squat down between the hips, torso upright.", "Stand back up through the whole foot."],
     ["Elbows high the whole time", "Chest up"]),
    ("Leg_Press", "Leg Press", "machine", "quads", "quads", "compound", ["glutes", "hamstrings"],
     ["Sit with your back flat and feet shoulder-width on the platform.", "Lower the sled until the knees are about 90 degrees.", "Press back up without locking the knees."],
     ["Lower back stays on the pad", "Knees follow the toes"]),
    ("Hack_Squat", "Hack Squat", "machine", "quads", "quads", "compound", ["glutes"],
     ["Stand in the machine with shoulders under the pads.", "Squat down until the thighs are about parallel.", "Drive back up."],
     ["Whole foot on the platform", "Controlled depth"]),
    ("Smith_Machine_Squat", "Smith Machine Squat", "machine", "quads", "quads", "compound", ["glutes"],
     ["Set the bar on your upper back with feet slightly in front.", "Squat down to about parallel.", "Stand back up."],
     ["Brace the core", "Knees track over the toes"]),
    ("Goblet_Squat", "Goblet Squat", "dumbbell", "quads", "quads", "compound", ["glutes", "abs"],
     ["Hold one dumbbell vertically against your chest.", "Squat down between the knees, chest up.", "Stand back up."],
     ["Elbows inside the knees at the bottom", "Heels down"]),
    ("Bulgarian_Split_Squat", "Bulgarian Split Squat", "dumbbell", "quads", "quads", "compound", ["glutes"],
     ["Stand in front of a bench with the back foot resting on it.", "Lower the back knee towards the floor.", "Drive up through the front foot."],
     ["Most weight on the front leg", "Torso tall"]),
    ("Dumbbell_Walking_Lunge", "Dumbbell Walking Lunge", "dumbbell", "quads", "quads", "compound", ["glutes", "hamstrings"],
     ["Hold dumbbells at your sides and step forward into a lunge.", "Lower until the back knee nearly touches the floor.", "Push up and step through into the next lunge."],
     ["Long steps", "Front knee over the foot"]),
    ("Dumbbell_Reverse_Lunge", "Dumbbell Reverse Lunge", "dumbbell", "quads", "quads", "compound", ["glutes"],
     ["Hold dumbbells at your sides.", "Step one foot back and lower the back knee.", "Return to standing and switch legs."],
     ["Push through the front heel", "Upright torso"]),
    ("Dumbbell_Step-Up", "Dumbbell Step-Up", "dumbbell", "quads", "quads", "compound", ["glutes"],
     ["Hold dumbbells and stand facing a box or bench.", "Step up and stand tall on top.", "Step down under control."],
     ["Drive through the top foot", "Don't push off the back foot"]),
    ("Bodyweight_Squat", "Bodyweight Squat", "bodyweight", "quads", "quads", "compound", ["glutes"],
     ["Stand with feet shoulder-width apart.", "Sit down and back until the thighs are about parallel.", "Stand back up."],
     ["Arms forward for balance", "Heels stay down"]),
    ("Sissy_Squat", "Sissy Squat", "bodyweight", "quads", "quads", "isolation", [],
     ["Hold a support and rise onto the balls of your feet.", "Lean back and bend the knees forward.", "Return to standing."],
     ["Straight line from knees to shoulders", "Go only as deep as is comfortable"]),
    # Hamstrings
    ("Romanian_Deadlift", "Romanian Deadlift", "barbell", "hamstrings", "hamstrings", "compound", ["glutes", "lower_back"],
     ["Stand holding the bar at the hips.", "Push the hips back and slide the bar down the thighs.", "Stand up by driving the hips forward."],
     ["Slight knee bend, flat back", "Feel the stretch, then stand"]),
    ("Dumbbell_Romanian_Deadlift", "Dumbbell Romanian Deadlift", "dumbbell", "hamstrings", "hamstrings", "compound", ["glutes"],
     ["Stand holding dumbbells in front of the thighs.", "Hinge at the hips, dumbbells close to the legs.", "Stand back up."],
     ["Hips back, not down", "Neutral neck"]),
    ("Lying_Leg_Curl", "Lying Leg Curl", "machine", "hamstrings", "hamstrings", "isolation", ["calves"],
     ["Lie face down with the pad just above the heels.", "Curl the heels towards the glutes.", "Lower slowly."],
     ["Hips stay down on the pad", "Pause at the top"]),
    ("Standing_Leg_Curl", "Standing Leg Curl", "machine", "hamstrings", "hamstrings", "isolation", [],
     ["Stand in the machine with the pad behind one ankle.", "Curl the heel up towards the glute.", "Lower under control."],
     ["Keep the hips still", "Full range"]),
    ("Good_Morning", "Good Morning", "barbell", "hamstrings", "hamstrings", "compound", ["lower_back", "glutes"],
     ["Rest a barbell on your upper back.", "Hinge forward at the hips with soft knees.", "Return to standing."],
     ["Flat back throughout", "Start light"]),
    ("Nordic_Hamstring_Curl", "Nordic Hamstring Curl", "bodyweight", "hamstrings", "hamstrings", "isolation", [],
     ["Kneel with your ankles anchored.", "Lower your body forward as slowly as you can.", "Catch yourself and push back up."],
     ["Straight line from knees to head", "Slow is the point"]),
    ("Single-Leg_Romanian_Deadlift", "Single-Leg Romanian Deadlift", "dumbbell", "hamstrings", "hamstrings", "compound", ["glutes"],
     ["Hold a dumbbell and stand on one leg.", "Hinge forward while the free leg extends behind you.", "Return to standing."],
     ["Hips level", "Slight bend in the standing knee"]),
    # Glutes
    ("Glute_Bridge", "Glute Bridge", "bodyweight", "glutes", "glutes", "isolation", ["hamstrings"],
     ["Lie on your back, knees bent, feet flat.", "Drive the hips up until the body is straight from knees to shoulders.", "Lower slowly."],
     ["Squeeze the glutes at the top", "Ribs down"]),
    ("Barbell_Glute_Bridge", "Barbell Glute Bridge", "barbell", "glutes", "glutes", "compound", ["hamstrings"],
     ["Lie on the floor with a padded bar across the hips.", "Drive the hips up.", "Lower under control."],
     ["Push through the heels", "Pause at the top"]),
    ("Hip_Abduction_Machine", "Hip Abduction Machine", "machine", "glutes", "glutes", "isolation", [],
     ["Sit with the pads on the outside of your knees.", "Push the knees apart.", "Return slowly."],
     ["Sit tall", "Control the way back"]),
    ("Hip_Adduction_Machine", "Hip Adduction Machine", "machine", "glutes", "adductors", "isolation", [],
     ["Sit with the pads on the inside of your knees.", "Squeeze the legs together.", "Open back slowly."],
     ["No bouncing", "Full squeeze"]),
    ("Cable_Glute_Kickback", "Cable Glute Kickback", "cable", "glutes", "glutes", "isolation", [],
     ["Attach an ankle strap to a low pulley.", "Kick the leg straight back.", "Return under control."],
     ["Don't arch the lower back", "Squeeze at the top"]),
    ("Cable_Pull-Through", "Cable Pull-Through", "cable", "glutes", "glutes", "compound", ["hamstrings"],
     ["Face away from a low pulley holding a rope between your legs.", "Hinge forward letting the rope pass back.", "Drive the hips forward to stand."],
     ["Hips do the work", "Arms just hold on"]),
    ("Kettlebell_Swing", "Kettlebell Swing", "kettlebell", "glutes", "glutes", "compound", ["hamstrings", "lower_back"],
     ["Stand with the kettlebell in front of you and hike it back between the legs.", "Snap the hips forward to swing it to chest height.", "Let it fall back and repeat."],
     ["Hinge, don't squat", "Arms are ropes"]),
    ("Sumo_Deadlift", "Sumo Deadlift", "barbell", "glutes", "glutes", "compound", ["quads", "hamstrings", "lower_back"],
     ["Take a wide stance, toes out, and grip the bar inside the knees.", "Push the knees out and stand up.", "Lower the bar back down."],
     ["Chest up", "Knees track over the toes"]),
    # Calves
    ("Standing_Calf_Raise", "Standing Calf Raise", "machine", "calves", "calves", "isolation", [],
     ["Stand with shoulders under the pads and the balls of the feet on the step.", "Rise up as high as you can.", "Lower into a deep stretch."],
     ["Pause at the top", "Full stretch at the bottom"]),
    ("Leg_Press_Calf_Raise", "Leg Press Calf Raise", "machine", "calves", "calves", "isolation", [],
     ["Sit in the leg press with the balls of the feet on the platform edge.", "Push the platform away with your toes.", "Let it come back to a stretch."],
     ["Knees stay straight", "Slow and full range"]),
    ("Single-Leg_Dumbbell_Calf_Raise", "Single-Leg Dumbbell Calf Raise", "dumbbell", "calves", "calves", "isolation", [],
     ["Stand on one foot on a step, holding a dumbbell.", "Rise onto the toes.", "Lower until the heel is below the step."],
     ["Hold something for balance", "No bouncing"]),
    ("Smith_Machine_Calf_Raise", "Smith Machine Calf Raise", "machine", "calves", "calves", "isolation", [],
     ["Stand on a step under the Smith bar.", "Rise onto your toes.", "Lower to a stretch."],
     ["Pause at the top", "Straight knees"]),
    # Core
    ("Crunch", "Crunch", "bodyweight", "core", "abs", "isolation", [],
     ["Lie on your back with knees bent.", "Curl the shoulders off the floor.", "Lower slowly."],
     ["Ribs towards the hips", "Don't pull on the neck"]),
    ("Hanging_Leg_Raise", "Hanging Leg Raise", "bodyweight", "core", "abs", "isolation", [],
     ["Hang from a bar with straight arms.", "Raise the legs to hip height or higher.", "Lower slowly."],
     ["No swinging", "Curl the pelvis up"]),
    ("Lying_Leg_Raise", "Lying Leg Raise", "bodyweight", "core", "abs", "isolation", [],
     ["Lie on your back, legs straight.", "Raise the legs until they point up.", "Lower slowly without touching the floor."],
     ["Lower back pressed down", "Bend the knees to make it easier"]),
    ("Cable_Crunch", "Cable Crunch", "cable", "core", "abs", "isolation", [],
     ["Kneel facing a high pulley holding a rope by your head.", "Crunch down, bringing the elbows to the thighs.", "Return slowly."],
     ["Round the spine; hips stay still", "Exhale as you crunch"]),
    ("Ab_Crunch_Machine", "Ab Crunch Machine", "machine", "core", "abs", "isolation", [],
     ["Sit in the machine and hold the handles.", "Crunch forward.", "Return slowly."],
     ["Move with the abs, not the arms", "Pause at the bottom"]),
    ("Russian_Twist", "Russian Twist", "bodyweight", "core", "obliques", "isolation", [],
     ["Sit with knees bent and lean back slightly.", "Rotate the torso side to side.", "Count each side as one rep."],
     ["Turn the shoulders, not just the arms", "Chest up"]),
    ("Ab_Wheel_Rollout", "Ab Wheel Rollout", "bodyweight", "core", "abs", "isolation", [],
     ["Kneel holding an ab wheel under the shoulders.", "Roll forward as far as you can control.", "Pull back to the start."],
     ["Don't let the hips sag", "Short range first"]),
    ("Bicycle_Crunch", "Bicycle Crunch", "bodyweight", "core", "obliques", "isolation", ["abs"],
     ["Lie on your back with hands by your head.", "Bring one elbow towards the opposite knee while extending the other leg.", "Alternate sides."],
     ["Slow and controlled", "Shoulder to knee, not elbow"]),
    ("Pallof_Press", "Pallof Press", "cable", "core", "obliques", "isolation", ["abs"],
     ["Stand side-on to a pulley at chest height holding the handle at the chest.", "Press the handle straight out and hold.", "Bring it back in."],
     ["Don't let the cable twist you", "Squeeze the glutes"]),
    ("Cable_Woodchopper", "Cable Woodchopper", "cable", "core", "obliques", "isolation", [],
     ["Stand side-on to a high pulley holding the handle with both hands.", "Pull it down and across your body.", "Return slowly."],
     ["Rotate through the torso", "Pivot the back foot"]),
    ("Decline_Sit-Up", "Decline Sit-Up", "bodyweight", "core", "abs", "isolation", [],
     ["Hook your feet on a decline bench and lie back.", "Sit up towards the knees.", "Lower slowly."],
     ["Controlled on the way down", "Arms across the chest"]),
    ("Dead_Bug", "Dead Bug", "bodyweight", "core", "abs", "isolation", [],
     ["Lie on your back with arms up and knees over the hips.", "Lower one arm and the opposite leg towards the floor.", "Return and switch sides."],
     ["Lower back stays down", "Move slowly"]),
    # Full body
    ("Trap_Bar_Deadlift", "Trap Bar Deadlift", "barbell", "full_body", "quads", "compound", ["glutes", "hamstrings", "upper_traps"],
     ["Stand inside the trap bar and grip the handles.", "Brace and stand straight up.", "Lower under control."],
     ["Push the floor away", "Chest up, hips and shoulders rise together"]),
    ("Dumbbell_Thruster", "Dumbbell Thruster", "dumbbell", "full_body", "quads", "compound", ["front_delt", "triceps", "glutes"],
     ["Hold dumbbells at the shoulders and squat down.", "Stand up and press the dumbbells overhead in one movement.", "Lower to the shoulders and repeat."],
     ["Use the legs to drive the press", "Brace the core"]),
    ("Burpee", "Burpee", "bodyweight", "full_body", "quads", "compound", ["mid_chest", "abs"],
     ["Squat down and place your hands on the floor.", "Jump the feet back to a plank, then back in.", "Jump up with arms overhead."],
     ["Land softly", "Keep a steady pace"]),
    ("Kettlebell_Goblet_Squat", "Kettlebell Goblet Squat", "kettlebell", "quads", "quads", "compound", ["glutes"],
     ["Hold a kettlebell by the horns at your chest.", "Squat down between the knees.", "Stand back up."],
     ["Chest up", "Elbows inside the knees"]),
    ("Kettlebell_Deadlift", "Kettlebell Deadlift", "kettlebell", "hamstrings", "hamstrings", "compound", ["glutes"],
     ["Stand over a kettlebell, feet hip-width.", "Hinge and grip the handle with both hands.", "Stand up tall, then lower it back down."],
     ["Flat back", "Bell between the feet"]),
    ("Landmine_Press", "Landmine Press", "barbell", "shoulders", "front_delt", "compound", ["upper_chest", "triceps"],
     ["Hold the end of a landmine bar at shoulder height.", "Press it up and forward until the arm is straight.", "Lower back to the shoulder."],
     ["Brace the core", "Press up and in"]),
    ("Neutral-Grip_Dumbbell_Press", "Neutral-Grip Dumbbell Press", "dumbbell", "chest", "mid_chest", "compound", ["triceps"],
     ["Lie on a bench holding dumbbells with palms facing each other.", "Press up to straight arms.", "Lower to the sides of the chest."],
     ["Elbows close to the body", "Squeeze the dumbbells together"]),
    ("Resistance_Band_Pull-Apart", "Band Pull-Apart", "bands", "shoulders", "rear_delt", "isolation", ["mid_back"],
     ["Hold a band in front of you at shoulder height, arms straight.", "Pull it apart until it touches the chest.", "Return slowly."],
     ["Squeeze the shoulder blades", "Arms stay straight"]),
    # Holds and carries (pilot feedback, D74): measured in seconds or metres, not reps (see MEASURE)
    ("Plank", "Plank", "bodyweight", "core", "abs", "isolation", ["obliques", "front_delt"],
     ["Rest on your forearms and toes, elbows under the shoulders.", "Lift the hips so the body is one straight line from head to heels.", "Hold, breathing steadily, then lower the knees."],
     ["Squeeze the glutes, ribs down", "Stop when the hips start to sag"]),
    ("Side_Plank", "Side Plank", "bodyweight", "core", "obliques", "isolation", ["abs", "glutes"],
     ["Lie on one side with the elbow under the shoulder and feet stacked.", "Lift the hips until the body is in one straight line.", "Hold, then switch sides; log one side's time."],
     ["Hips high and forward", "Bend the bottom knee to make it easier"]),
    ("Dead_Hang", "Dead Hang", "bodyweight", "forearms", "forearms", "isolation", ["lats", "upper_traps"],
     ["Grip a pull-up bar a little wider than the shoulders.", "Lift the feet and hang with straight arms.", "Hold, then step down under control."],
     ["Shoulders gently pulled down", "Use a box to get up and down"]),
    ("Wall_Sit", "Wall Sit", "bodyweight", "quads", "quads", "isolation", ["glutes"],
     ["Stand with your back against a wall, feet a step in front of you.", "Slide down until the knees are bent about 90 degrees.", "Hold, then slide back up."],
     ["Knees over the ankles", "Back flat against the wall"]),
    ("Farmers_Carry", "Farmer's Carry", "dumbbell", "full_body", "forearms", "compound", ["upper_traps", "abs", "glutes"],
     ["Pick up a heavy dumbbell in each hand with a flat back.", "Stand tall and walk with short, steady steps.", "Set the weights down under control at the end."],
     ["Shoulders back, chest up", "Don't let the weights swing"]),
]

# What a set records when it isn't reps (R19): these get no engine config, and the app logs seconds
# or metres. A carry keeps its weight step, so it is weight + distance.
MEASURE = {
    "Plank": "time",
    "Side_Plank": "time",
    "Dead_Hang": "time",
    "Wall_Sit": "time",
    "Farmers_Carry": "distance",
}

# Gym names that word search can't reach from the catalog name (pilot feedback, D73). Search already
# ignores hyphens, spaces, plurals and word order, so only different words belong here.
ALIASES = {
    "Back_Extension": ["hyperextension", "back hyper"],
    "Romanian_Deadlift": ["rdl"],
    "Dumbbell_Romanian_Deadlift": ["dumbbell rdl"],
    "Barbell_Overhead_Press": ["ohp", "military press"],
    "Side_Lateral_Raise": ["side raise"],
    "Hip_Abduction_Machine": ["abductor", "outer thigh"],
    "Hip_Adduction_Machine": ["adductor", "inner thigh"],
    "Butterfly": ["butterfly"],
    "Seated_Leg_Curl": ["seated leg curl"],
    "Cable_Crossover": ["cable fly"],
    "Trap_Bar_Deadlift": ["hex bar deadlift"],
    "Barbell_Bench_Press": ["flat bench press"],
    "Dumbbell_Bench_Press": ["flat dumbbell press"],
    "EZ-Bar_Skullcrusher": ["lying triceps extension"],
    "Crunch": ["crunches", "sit up"],
    "Plank": ["front plank", "forearm plank"],
    "Farmers_Carry": ["farmer walk", "farmers walk", "loaded carry"],
    "Dead_Hang": ["bar hang"],
    "Wall_Sit": ["wall squat hold"],
    "Push-Up": ["press up"],
    "Close-Grip_Front_Lat_Pulldown": ["lat pull down"],
    "Dumbbell_Walking_Lunge": ["lunges"],
}


def rest_for(ex_id):
    return LONG_REST_S if ex_id in LONG_REST else DEFAULT_REST_S


def entry(ex_id, name, equip, group, target, movement, secondary, steps, cues):
    e = {
        "id": ex_id, "name": name, "aliases": [], "equipment": None if equip == "bodyweight" else equip,
        "primary_muscles": [group.replace("_", " ")], "target_muscle": target, "movement_type": movement,
        "muscle_size": None, "rep_scheme": None, "rep_step": None, "weight_step_g": STEP.get(equip),
        "image_paths": [], "instructions": steps, "cues": cues,
        "muscle_group": group, "secondary_muscles": secondary, "default_rest_s": rest_for(ex_id),
    }
    if equip in ENGINE_EQUIPMENT:
        small = group in SMALL_GROUPS or target == "upper_traps"
        high = group in HIGH_REP_GROUPS
        e.update(muscle_size="small" if small else "big", rep_scheme="high_rep" if high else "standard",
                 rep_step=3 if high else 2)
    return e


def main():
    # Re-runnable: keep the 16 originals from the current file, regenerate the library from LIB.
    original = [e for e in json.loads(OUT.read_text()) if e["id"] in ORIGINAL]
    assert len(original) == len(ORIGINAL), "an original exercise is missing from exercises.json"
    out = []
    for e in original:
        e = {k: v for k, v in e.items() if k not in ("muscle_group", "secondary_muscles", "default_rest_s")}
        group, secondary, _ = ORIGINAL[e["id"]]
        e.update(muscle_group=group, secondary_muscles=secondary, default_rest_s=rest_for(e["id"]))
        out.append(e)
    seen = {e["id"] for e in out}
    for row in LIB:
        e = entry(*row)
        assert e["id"] not in seen, e["id"]
        seen.add(e["id"])
        out.append(e)
    for e in out:
        e["aliases"] += [a for a in ALIASES.get(e["id"], []) if a not in e["aliases"]]
        if e["id"] in MEASURE:
            e.update(measure=MEASURE[e["id"]], muscle_size=None, rep_scheme=None, rep_step=None, default_rest_s=DEFAULT_REST_S)
    assert {e["id"] for e in out} >= MEASURE.keys(), "a measure names a missing exercise"
    assert {e["id"] for e in out} >= ALIASES.keys(), "an alias names a missing exercise"
    assert {e["id"] for e in out} >= LONG_REST, "a long rest names a missing exercise"
    OUT.write_text(json.dumps(out, indent=2, ensure_ascii=False) + "\n")
    print(f"{len(out)} exercises ({len(original)} original + {len(LIB)} new)")


if __name__ == "__main__":
    main()
