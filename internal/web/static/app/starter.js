// Starting guess for the cold-start question (D67): "What weight do you usually lift?" opens on a
// common working weight for 10–12 reps for someone a few months into training, so most people move
// it a few steps, not forty. Only a prefill: the user confirms it, and the engine's R13 (round down to
// the step, at least the lightest option) still applies. Dumbbells are per hand; machines and cables
// are the stack number. Kilograms.
const KG = {
  // Barbell (the empty Olympic bar is 20)
  Barbell_Squat: 40, Front_Squat: 30, Barbell_Deadlift: 60, Trap_Bar_Deadlift: 60, Sumo_Deadlift: 60,
  Romanian_Deadlift: 40, Good_Morning: 20, Barbell_Bench_Press: 40, Decline_Barbell_Bench_Press: 40,
  Incline_Barbell_Bench_Press: 30, 'Close-Grip_Bench_Press': 30, Barbell_Overhead_Press: 25,
  Landmine_Press: 20, Bent_Over_Barbell_Row: 40, Barbell_Hip_Thrust: 40, Barbell_Glute_Bridge: 40,
  Upright_Barbell_Row: 20, Barbell_Curl: 20, Barbell_Shrug: 40,
  // EZ bar
  'EZ-Bar_Curl': 15, 'Reverse_Grip_EZ-Bar_Curl': 10, 'EZ-Bar_Skullcrusher': 15,
  // Dumbbell, per hand
  Dumbbell_Shoulder_Press: 10, Arnold_Press: 7.5, Dumbbell_Romanian_Deadlift: 12.5,
  'Single-Leg_Romanian_Deadlift': 7.5, 'One-Arm_Dumbbell_Row': 15, 'Chest-Supported_Dumbbell_Row': 10,
  Dumbbell_Bench_Press: 15, 'Neutral-Grip_Dumbbell_Press': 12.5, Incline_Dumbbell_Press: 12.5,
  Goblet_Squat: 15, Bulgarian_Split_Squat: 7.5, Dumbbell_Walking_Lunge: 7.5, Dumbbell_Reverse_Lunge: 7.5,
  'Dumbbell_Step-Up': 7.5, Dumbbell_Thruster: 7.5, Dumbbell_Upright_Row: 7.5,
  'Two-Arm_Dumbbell_Preacher_Curl': 5, Dumbbell_Bicep_Curl: 7.5, Incline_Dumbbell_Curl: 5,
  Concentration_Curl: 7.5, Hammer_Curls: 7.5, 'Single-Leg_Dumbbell_Calf_Raise': 10, Dumbbell_Wrist_Curl: 5,
  Front_Dumbbell_Raise: 5, Dumbbell_Flyes: 7.5, Bent_Over_Reverse_Fly: 5, Side_Lateral_Raise: 5,
  Dumbbell_Overhead_Triceps_Extension: 10, Dumbbell_Triceps_Kickback: 5, Incline_Dumbbell_Flyes: 7.5,
  Dumbbell_Shrug: 15,
  // Cable stack
  'Cable_Pull-Through': 20, 'Close-Grip_Front_Lat_Pulldown': 35, 'Wide-Grip_Lat_Pulldown': 35,
  'Single-Arm_Cable_Row': 15, Seated_Cable_Rows: 35, Cable_Crunch: 25, Cable_Curl: 15, Rope_Hammer_Curl: 15,
  Cable_Glute_Kickback: 5, 'Straight-Arm_Pulldown': 15, Cable_Crossover: 10, Pallof_Press: 10,
  Cable_Woodchopper: 10, Cable_Rear_Delt_Fly: 5, Face_Pull: 15, Cable_Lateral_Raise: 5, Triceps_Pushdown: 20,
  Rope_Triceps_Pushdown: 15, Overhead_Cable_Triceps_Extension: 15, Low_Cable_Crossover: 10,
  // Machine
  Machine_Shoulder_Press: 20, 'T-Bar_Row': 20, Seated_Machine_Row: 30, Machine_Chest_Press: 30,
  Smith_Machine_Bench_Press: 30, Leg_Press: 80, Hack_Squat: 40, Smith_Machine_Squat: 40,
  Ab_Crunch_Machine: 20, Hip_Adduction_Machine: 30, Hip_Abduction_Machine: 30, Machine_Preacher_Curl: 15,
  Seated_Calf_Raise: 20, Standing_Calf_Raise: 40, Leg_Press_Calf_Raise: 60, Smith_Machine_Calf_Raise: 40,
  Seated_Leg_Curl: 25, Lying_Leg_Curl: 20, Standing_Leg_Curl: 10, Butterfly: 25, Pec_Deck_Fly: 25,
  Leg_Extensions: 25, Reverse_Machine_Flyes: 20, Machine_Lateral_Raise: 10, Machine_Triceps_Extension: 20,
  // Kettlebell
  Kettlebell_Swing: 12, Kettlebell_Deadlift: 16, Kettlebell_Goblet_Squat: 12,
  // Carries (D74), per hand
  Farmers_Carry: 20,
};

// FALLBACK covers an exercise added later without an entry: by equipment, compound or isolation.
const FALLBACK = {
  barbell: [40, 20], ez_bar: [15, 15], dumbbell: [12.5, 7.5], cable: [30, 15], machine: [40, 20], kettlebell: [12, 8],
};

// starterWeight returns the prefill in grams: rounded to the exercise's step, never below the lightest
// option (the empty bar for a barbell, else one step), as the engine would.
export function starterWeight(ex) {
  const step = ex.weight_step_g > 0 ? ex.weight_step_g : 2500;
  const fb = FALLBACK[ex.equipment];
  const kg = KG[ex.id] ?? (fb ? fb[ex.movement_type === 'compound' ? 0 : 1] : 10);
  const lightest = ex.equipment === 'barbell' ? 20000 : step;
  return Math.max(lightest, Math.round((kg * 1000) / step) * step);
}
